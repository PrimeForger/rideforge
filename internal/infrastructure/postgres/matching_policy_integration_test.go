package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/application"
	"github.com/ashadashraf/ride-hail-app/internal/application/matching"
	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

func TestPersistedMatchingPolicyCapsAllAttempts(t *testing.T) {
	db, _, drivers := dispatchTestDB(t)
	ctx := context.Background()
	id := uuid.New()
	insertDispatchRide(t, db, id, ride.StatusMatching, nil)
	var deadline time.Time
	var maximum, delay int
	var remaining float64
	if err := db.QueryRow(`SELECT matching_deadline_at,matching_max_attempts,matching_retry_interval_ms,extract(epoch FROM matching_deadline_at-clock_timestamp()) FROM rides WHERE id=$1`, id).Scan(&deadline, &maximum, &delay, &remaining); err != nil {
		t.Fatal(err)
	}
	if maximum != 5 || delay != 10000 || remaining < 115 || remaining > 120 {
		t.Fatalf("policy %d/%d remaining=%f", maximum, delay, remaining)
	}
	driverIDs := make([]uuid.UUID, 15)
	for i := range driverIDs {
		driverIDs[i] = uuid.New()
		insertDispatchDriver(t, db, driverIDs[i], "ONLINE")
	}
	for expected := 0; expected < 5; expected++ {
		err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error {
			generation, err := drivers.ClaimMatchingAttemptTx(ctx, tx, id, expected)
			if err != nil {
				return err
			}
			if generation != expected+1 {
				t.Fatalf("generation=%d", generation)
			}
			// Every attempt made authoritative offers, not empty attempts.
			for i := 0; i < 3; i++ {
				if err := drivers.InsertRideOfferTx(ctx, tx, id, driverIDs[expected*3+i], generation, generation, time.Minute); err != nil {
					return err
				}
			}
			_, err = tx.Exec(`UPDATE ride_driver_offers SET status='TIMEOUT' WHERE ride_id=$1`, id)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error {
		n, err := postgres.NewDriverRepository(db).ClaimMatchingAttemptTx(ctx, tx, id, 5)
		if n != 5 || !errors.Is(err, ports.ErrMatchingBudgetExhausted) {
			t.Fatalf("sixth claim=%d/%v", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var after time.Time
	var generation int
	if err := db.QueryRow(`SELECT matching_deadline_at,dispatch_attempt FROM rides WHERE id=$1`, id).Scan(&after, &generation); err != nil {
		t.Fatal(err)
	}
	if !after.Equal(deadline) || generation != 5 {
		t.Fatal("policy or budget reset")
	}
}

func TestDelayedRetryDoesNotBlockAuthoritativeCancellation(t *testing.T) {
	db, rides, _ := dispatchTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	// ClaimNext is global. Shadow the outbox on one pinned session so pending
	// work from other fixture runs cannot masquerade as this ride's claim.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if _, err := db.ExecContext(ctx, `CREATE TEMP TABLE outbox_events (LIKE public.outbox_events INCLUDING ALL)`); err != nil {
		t.Fatal(err)
	}
	id := uuid.New()
	insertDispatchRide(t, db, id, ride.StatusMatching, nil)
	relay := postgres.NewOutboxRepository(db)
	txManager := postgres.NewTxManager(db)
	if err := txManager.WithinTx(ctx, func(tx *sql.Tx) error {
		event := outbox.NewEvent(id, "matching.retry", []byte(`{}`))
		event.Delay = 10 * time.Second
		return relay.Insert(ctx, tx, event)
	}); err != nil {
		t.Fatal(err)
	}
	cancellationStarted := time.Now()
	if err := txManager.WithinTx(ctx, func(tx *sql.Tx) error {
		r, err := rides.GetByIDForUpdateTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := r.Transition(ride.StatusCancelled); err != nil {
			return err
		}
		if err := rides.SaveTx(ctx, tx, r); err != nil {
			return err
		}
		return relay.Insert(ctx, tx, outbox.NewEvent(id, "ride.cancelled", []byte(`{}`)))
	}); err != nil {
		t.Fatal(err)
	}
	r, err := rides.GetByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != ride.StatusCancelled {
		t.Fatal("cancellation did not commit")
	}
	cancellationCommitted := time.Now()
	claim, err := relay.ClaimNext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if claim != nil {
		t.Fatal("later cancellation notification overtook delayed retry")
	}
	// Measure the real PostgreSQL due-time/order boundary. This is relay
	// claim eligibility, not broker acknowledgement or connected-client receipt;
	// the current application has no cancellation endpoint/event handler.
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for claim == nil {
		select {
		case <-ctx.Done():
			t.Fatal("delayed head did not become claimable:", ctx.Err())
		case <-ticker.C:
			claim, err = relay.ClaimNext(ctx)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if claim.Event.EventType != "matching.retry" {
		t.Fatal("terminal notification bypassed aggregate order")
	}
	if ok, err := relay.MarkPublished(ctx, claim.Event.ID, claim.Token); err != nil || !ok {
		t.Fatalf("finalize head: %v/%v", ok, err)
	}
	notification, err := relay.ClaimNext(ctx)
	if err != nil || notification == nil || notification.Event.EventType != "ride.cancelled" {
		t.Fatalf("later notification not claimable after head: %v", err)
	}
	t.Logf("authoritative cancellation commit=%s; later cancellation-row claim eligibility=%s after commit (not client delivery)", cancellationCommitted.Sub(cancellationStarted), time.Since(cancellationCommitted))
}

func TestMatchingDeadlineWorkerAndOfferCap(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	ctx := context.Background()
	id, driver := uuid.New(), uuid.New()
	insertDispatchDriver(t, db, driver, "ONLINE")
	insertDispatchRide(t, db, id, ride.StatusMatching, nil)
	err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error {
		g, err := drivers.ClaimMatchingAttemptTx(ctx, tx, id, 0)
		if err != nil {
			return err
		}
		return drivers.InsertRideOfferTx(ctx, tx, id, driver, g, g, 10*time.Minute)
	})
	if err != nil {
		t.Fatal(err)
	}
	var capped bool
	if err := db.QueryRow(`SELECT o.expires_at=r.matching_deadline_at FROM ride_driver_offers o JOIN rides r ON r.id=o.ride_id WHERE r.id=$1`, id).Scan(&capped); err != nil {
		t.Fatal(err)
	}
	if !capped {
		t.Fatal("offer exceeded overall deadline")
	}
	if _, err := db.Exec(`UPDATE rides SET matching_deadline_at=clock_timestamp()-interval '1 second' WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	// Even a malformed future offer cannot defeat independent deadline enforcement.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := drivers.MarkDriverAcceptedTx(ctx, tx, id, driver); !errors.Is(err, ports.ErrOfferUnavailable) {
		t.Fatalf("deadline acceptance=%v", err)
	}
	_ = tx.Rollback()
	empty := uuid.New()
	insertDispatchRide(t, db, empty, ride.StatusRequested, nil)
	cancelled := uuid.New()
	insertDispatchRide(t, db, cancelled, ride.StatusCancelled, nil)
	if _, err := db.Exec(`UPDATE rides SET matching_deadline_at=clock_timestamp()-interval '1 second' WHERE id IN ($1,$2)`, empty, cancelled); err != nil {
		t.Fatal(err)
	}
	worker := matching.NewOfferExpirationWorker(postgres.NewOfferExpirationRepository(db), postgres.NewTxManager(db), postgres.NewOutboxRepository(db), dispatchTestLocker{}, time.Second, 50, zap.NewNop())
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- worker.RunOnce(ctx) }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, rideID := range []uuid.UUID{id, empty} {
		var status string
		var events, pending int
		if err := db.QueryRow(`SELECT status,(SELECT count(*) FROM outbox_events WHERE aggregate_id=r.id AND event_type='ride.matching_failed'),(SELECT count(*) FROM ride_driver_offers WHERE ride_id=r.id AND status='OFFERED') FROM rides r WHERE id=$1`, rideID).Scan(&status, &events, &pending); err != nil {
			t.Fatal(err)
		}
		if status != "MATCHING_FAILED" || events != 1 || pending != 0 {
			t.Fatalf("deadline outcome=%s events=%d pending=%d", status, events, pending)
		}
	}
	service := application.NewRideService(rides, postgres.NewTxManager(db), postgres.NewOutboxRepository(db), nil, nil, postgres.NewDriverRepository(db))
	if err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error { return service.StartMatchingTx(ctx, tx, empty) }); err != nil {
		t.Fatalf("late request after deadline: %v", err)
	}
	var state string
	if err := db.QueryRow(`SELECT status FROM rides WHERE id=$1`, cancelled).Scan(&state); err != nil {
		t.Fatal(err)
	}
	if state != "CANCELLED" {
		t.Fatal("deadline overrode cancellation")
	}
}

func TestMatchingPolicyMigrationRejectsActiveRideReset(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	id := uuid.New()
	insertDispatchRide(t, db, id, ride.StatusMatching, nil)
	for _, direction := range []string{"up", "down"} {
		migration, err := os.ReadFile("../../../migrations/000008_matching_policy." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		tx, err := db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(string(migration))
		_ = tx.Rollback()
		if err == nil || !strings.Contains(err.Error(), "drain or recreate") {
			t.Fatalf("%s reset guard: %v", direction, err)
		}
	}
}
