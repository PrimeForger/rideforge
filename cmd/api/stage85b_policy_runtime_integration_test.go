//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

// Uses the disposable no-grant seed-407 market established by the runtime
// workload. Cancellation has no HTTP endpoint; its domain/repository boundary
// is exercised while the actual workers consume the delayed retry.
func TestStage85BPolicyRuntime(t *testing.T) {
	if os.Getenv("STAGE85B_POLICY_RUN") != "1" {
		t.Skip("explicit disposable policy scenario required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", os.Getenv("POSTGRES_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rdb := goredis.NewClient(&goredis.Options{Addr: os.Getenv("REDIS_TEST_ADDR")})
	defer rdb.Close()
	var lat, lng float64
	seed := int64(baselineEnvInt(t, "STAGE85B_POLICY_SEED", 407, 1, 1<<31-1))
	if err := db.QueryRowContext(ctx, `SELECT pickup_latitude,pickup_longitude FROM rides WHERE pickup_service_area_id=$1 LIMIT 1`, baselineID(seed, "area", 0)).Scan(&lat, &lng); err != nil {
		t.Fatal(err)
	}
	type evidence struct {
		RideID               uuid.UUID `json:"ride_id"`
		Outcome              string    `json:"outcome"`
		AttemptBefore        int       `json:"attempt_before"`
		AttemptAfter         int       `json:"attempt_after"`
		RetryDue             time.Time `json:"retry_due"`
		Deadline             time.Time `json:"original_deadline"`
		Offers               int       `json:"offers"`
		FailedBeforeRetryDue bool      `json:"failed_before_retry_due"`
	}
	var results []evidence
	for i, operation := range []string{"deadline", "cancellation"} {
		api := []string{os.Getenv("STAGE84_API1_URL"), os.Getenv("STAGE84_API2_URL")}[i]
		status, body := stage84PostJSON(ctx, api+"/rides", map[string]any{
			"rider_id": uuid.New(), "pickup_latitude": lat, "pickup_longitude": lng,
			"destination_latitude": lat, "destination_longitude": lng,
		}, "")
		if status != http.StatusCreated {
			t.Fatalf("creation status %d", status)
		}
		var created struct {
			RideID uuid.UUID `json:"ride_id"`
		}
		if err := json.Unmarshal(body, &created); err != nil {
			t.Fatal(err)
		}
		e := evidence{RideID: created.RideID}
		if err := stage84Eventually(ctx, func() (bool, error) {
			err := db.QueryRowContext(ctx, `SELECT r.dispatch_attempt,r.matching_deadline_at,e.next_attempt_at FROM rides r JOIN outbox_events e ON e.aggregate_id=r.id WHERE r.id=$1 AND e.event_type='matching.retry' AND NOT e.published AND e.next_attempt_at>clock_timestamp()`, e.RideID).Scan(&e.AttemptBefore, &e.Deadline, &e.RetryDue)
			if err == sql.ErrNoRows {
				return false, nil
			}
			return err == nil, err
		}); err != nil {
			t.Fatal(err)
		}
		if operation == "deadline" {
			// Fault-injected persisted deadline; the worker, not the test, must
			// persist failure and publish its terminal demand projection event.
			if _, err := db.ExecContext(ctx, `UPDATE rides SET matching_deadline_at=clock_timestamp()-interval '1 second' WHERE id=$1`, e.RideID); err != nil {
				t.Fatal(err)
			}
			if err := stage84Eventually(ctx, func() (bool, error) {
				var state string
				err := db.QueryRowContext(ctx, `SELECT status,EXISTS(SELECT 1 FROM outbox_events WHERE aggregate_id=r.id AND event_type='matching.retry' AND NOT published AND next_attempt_at>clock_timestamp()) FROM rides r WHERE id=$1`, e.RideID).Scan(&state, &e.FailedBeforeRetryDue)
				return state == "MATCHING_FAILED", err
			}); err != nil {
				t.Fatal(err)
			}
			if !e.FailedBeforeRetryDue {
				t.Fatal("deadline termination was not observed independently before the future retry")
			}
			if err := stage84Eventually(ctx, func() (bool, error) {
				var state string
				if err := db.QueryRowContext(ctx, `SELECT status FROM rides WHERE id=$1`, e.RideID).Scan(&state); err != nil {
					return false, err
				}
				active, err := rdb.HGet(ctx, "demand:ride:"+e.RideID.String(), "active").Result()
				return state == "MATCHING_FAILED" && active == "0", err
			}); err != nil {
				t.Fatal(err)
			}
		} else {
			repo := postgres.NewRideRepository(db)
			if err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error {
				r, err := repo.GetByIDForUpdateTx(ctx, tx, e.RideID)
				if err != nil {
					return err
				}
				if err := r.Transition(ride.StatusCancelled); err != nil {
					return err
				}
				return repo.SaveTx(ctx, tx, r)
			}); err != nil {
				t.Fatal(err)
			}
			// Confirm cancellation is effective before the future retry is due.
			r, err := repo.GetByID(ctx, e.RideID)
			if err != nil || r.Status != ride.StatusCancelled || !time.Now().Before(e.RetryDue) {
				t.Fatal("cancellation did not take effect immediately")
			}
		}
		if err := stage84Eventually(ctx, func() (bool, error) {
			var pending int
			err := db.QueryRowContext(ctx, `SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND NOT published`, e.RideID).Scan(&pending)
			return pending == 0, err
		}); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, `SELECT status,dispatch_attempt,(SELECT count(*) FROM ride_driver_offers WHERE ride_id=r.id) FROM rides r WHERE id=$1`, e.RideID).Scan(&e.Outcome, &e.AttemptAfter, &e.Offers); err != nil {
			t.Fatal(err)
		}
		want := "MATCHING_FAILED"
		if operation == "cancellation" {
			want = "CANCELLED"
		}
		if e.Outcome != want || e.AttemptBefore != e.AttemptAfter || e.Offers != 0 {
			t.Fatalf("stale retry changed terminal ride: %+v", e)
		}
		results = append(results, e)
	}
	data, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("STAGE85B_POLICY_RESULT"); path != "" {
		if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
