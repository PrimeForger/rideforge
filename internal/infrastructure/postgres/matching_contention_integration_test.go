package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/application"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/candidate"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/strategy"
	"github.com/ashadashraf/ride-hail-app/internal/application/matching"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	redisadapter "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type timedClaimRepository struct {
	ports.DriverRepository
	lockStart, locked time.Time
	pid               int
}

func (r *timedClaimRepository) ClaimMatchingAttemptTx(ctx context.Context, tx *sql.Tx, id uuid.UUID, expected ...int) (int, error) {
	r.lockStart = time.Now()
	g, err := r.DriverRepository.ClaimMatchingAttemptTx(ctx, tx, id, expected...)
	r.locked = time.Now()
	if err == nil {
		err = tx.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&r.pid)
	}
	return g, err
}

// The transport and pause are real Redis; the empty discovery result and
// deterministic ranking fixture deliberately isolate transaction occupancy.
type pausedRedisDiscovery struct {
	client  *redisadapter.Client
	delay   time.Duration
	entered chan struct{}
}

func (d pausedRedisDiscovery) FindCandidates(ctx context.Context, _ search.Request) (search.Result, error) {
	if d.delay > 0 {
		if err := d.client.GetRaw().Do(ctx, "CLIENT", "PAUSE", d.delay.Milliseconds(), "ALL").Err(); err != nil {
			return search.Result{}, err
		}
	}
	close(d.entered)
	err := d.client.GetRaw().Ping(ctx).Err()
	return search.Result{Candidates: candidate.NewCollection(0)}, err
}

type contentionObservation struct {
	Case                  string  `json:"case"`
	DelayMS               int64   `json:"redis_response_pause_ms"`
	TransactionMS         float64 `json:"transaction_ms"`
	AcquisitionMS         float64 `json:"begin_acquisition_ms"`
	LockWaitMS            float64 `json:"claim_lock_wait_ms"`
	LockHoldLowerMS       float64 `json:"ride_lock_hold_lower_ms"`
	LockHoldUpperMS       float64 `json:"ride_lock_hold_upper_ms"`
	CommitMS              float64 `json:"finalization_ms"`
	ConcurrentOperationMS float64 `json:"concurrent_operation_ms"`
	ActivityState         string  `json:"activity_state"`
	WaitEvent             string  `json:"wait_event"`
	TransactionAgeMS      float64 `json:"server_transaction_age_ms"`
	ConnectionsInUse      int     `json:"connections_in_use_snapshot"`
	PoolWaits             int64   `json:"pool_wait_count_delta"`
	BlockedBackends       int     `json:"blocked_backends_observed"`
	BlockedWaitLowerMS    float64 `json:"server_blocked_wait_lower_ms"`
	DeadlineDelayMS       float64 `json:"deadline_transition_delay_ms,omitempty"`
	Status                string  `json:"final_status"`
	Generation            int     `json:"generation"`
	Offers                int     `json:"offers"`
	Error                 string  `json:"matching_error,omitempty"`
}

func TestMatchingTransactionRedisContention(t *testing.T) {
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("Redis required")
		}
		t.Skip("Redis not configured")
	}
	client, err := redisadapter.NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer client.GetRaw().Close()
	var observations []contentionObservation
	for _, tc := range []struct {
		name   string
		delay  time.Duration
		action string
	}{
		{"healthy", 0, ""}, {"delay100", 100 * time.Millisecond, ""},
		{"delay500", 500 * time.Millisecond, ""}, {"delay1000", time.Second, ""},
		{"beyond_discovery_timeout", 2500 * time.Millisecond, ""},
		{"cancellation", time.Second, "cancel"}, {"deadline", time.Second, "deadline"},
		{"route_revocation", time.Second, "route"}, {"grant_revocation", time.Second, "grant"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, rides, drivers := dispatchTestDB(t)
			db.SetMaxOpenConns(10)
			db.SetMaxIdleConns(5)
			ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
			defer cancel()
			id, driver := uuid.New(), uuid.New()
			insertDispatchRide(t, db, id, ride.StatusMatching, nil)
			ids := []uuid.UUID(nil)
			if tc.action == "route" || tc.action == "grant" || tc.action == "deadline" {
				insertDispatchDriver(t, db, driver, "ONLINE")
				ids = []uuid.UUID{driver}
			}
			if tc.action == "deadline" {
				if _, err := db.Exec(`UPDATE rides SET matching_deadline_at=clock_timestamp()+interval '200 milliseconds' WHERE id=$1`, id); err != nil {
					t.Fatal(err)
				}
			}
			claim := &timedClaimRepository{DriverRepository: drivers}
			entered := make(chan struct{})
			discovery := strategy.NewFallbackStrategy(nil, pausedRedisDiscovery{client, tc.delay, entered}, nil, search.Limits{Timeout: 2 * time.Second})
			geo := postgres.NewPostGISResolver(db)
			cfg := config.Load()
			locker := redisadapter.NewRedisDriverLocker(client, redisadapter.DriverLockerOptions{LockTTL: 20 * time.Second})
			engine := application.NewMatchingEngine(claim, locker, postgres.NewOutboxRepository(db), geo, postgres.NewServiceAreaPolicyRepository(geo), postgres.NewDriverAuthorizationRepository(db), discovery, outcomePipeline{ids}, cfg, matching.NewRetryPolicy(cfg.MatchingRetry), zap.NewNop())
			before := db.Stats()
			txStarted := time.Now()
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			begun := time.Now()
			finished := make(chan error, 1)
			go func() { finished <- engine.HandleMatchingStarted(ctx, tx, id, 0) }()
			select {
			case <-entered:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			o := contentionObservation{Case: tc.name, DelayMS: tc.delay.Milliseconds(), AcquisitionMS: ms(begun.Sub(txStarted))}
			if err := db.QueryRowContext(ctx, `SELECT state,COALESCE(wait_event,''),EXTRACT(EPOCH FROM clock_timestamp()-xact_start)*1000 FROM pg_stat_activity WHERE pid=$1`, claim.pid).Scan(&o.ActivityState, &o.WaitEvent, &o.TransactionAgeMS); err != nil {
				t.Fatal(err)
			}
			o.ConnectionsInUse = db.Stats().InUse
			type operationResult struct {
				err      error
				duration time.Duration
			}
			opDone := make(chan operationResult, 1)
			opStarted := time.Now()
			if tc.action != "" {
				go func() {
					var err error
					switch tc.action {
					case "cancel":
						err = postgres.NewTxManager(db).WithinTx(ctx, func(other *sql.Tx) error {
							r, err := rides.GetByIDForUpdateTx(ctx, other, id)
							if err != nil {
								return err
							}
							r.Status = ride.StatusCancelled
							return rides.SaveTx(ctx, other, r)
						})
					case "deadline":
						// Await the actual PostgreSQL deadline rather than a guessed sleep.
						for {
							var due bool
							err = db.QueryRowContext(ctx, `SELECT matching_deadline_at<=clock_timestamp() FROM rides WHERE id=$1`, id).Scan(&due)
							if err != nil || due {
								break
							}
							select {
							case <-time.After(10 * time.Millisecond):
							case <-ctx.Done():
								err = ctx.Err()
							}
							if err != nil {
								break
							}
						}
						if err == nil {
							err = matching.NewOfferExpirationWorker(postgres.NewOfferExpirationRepository(db), postgres.NewTxManager(db), postgres.NewOutboxRepository(db), locker, time.Second, 50, zap.NewNop()).RunOnce(ctx)
						}
					case "route":
						g, _ := dispatchGeography.Load(db)
						_, err = db.ExecContext(ctx, `UPDATE service_area_routes SET active=false WHERE id=$1`, g.(dispatchTestGeography).route)
					case "grant":
						_, err = db.ExecContext(ctx, `UPDATE driver_region_authorizations SET active=false WHERE driver_id=$1`, driver)
					}
					opDone <- operationResult{err, time.Since(opStarted)}
				}()
			}
			if tc.action == "cancel" || tc.action == "route" || tc.action == "deadline" {
				// Observe a real PostgreSQL blocker relationship before allowing the
				// matching transaction to finish. The Redis pause supplies the window.
				for {
					if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid))`, claim.pid).Scan(&o.BlockedBackends); err != nil {
						t.Fatal(err)
					}
					if o.BlockedBackends > 0 {
						break
					}
					select {
					case <-time.After(5 * time.Millisecond):
					case <-ctx.Done():
						t.Fatal("no blocker observed", ctx.Err())
					}
				}
				o.ConnectionsInUse = db.Stats().InUse
			}
			matchingErr := <-finished
			callbackDone := time.Now()
			if o.BlockedBackends > 0 {
				if err := db.QueryRowContext(ctx, `SELECT COALESCE(max(EXTRACT(EPOCH FROM clock_timestamp()-waitstart)*1000),0) FROM pg_locks WHERE NOT granted AND $1=ANY(pg_blocking_pids(pid))`, claim.pid).Scan(&o.BlockedWaitLowerMS); err != nil {
					t.Fatal(err)
				}
			}
			if matchingErr != nil {
				_ = tx.Rollback()
				o.Error = matchingErr.Error()
			} else if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			ended := time.Now()
			if tc.action != "" {
				operation := <-opDone
				if operation.err != nil {
					t.Fatal(operation.err)
				}
				o.ConcurrentOperationMS = ms(operation.duration)
			}
			o.TransactionMS = ms(ended.Sub(begun))
			o.LockWaitMS = ms(claim.locked.Sub(claim.lockStart))
			o.LockHoldLowerMS = ms(ended.Sub(claim.locked))
			o.LockHoldUpperMS = ms(ended.Sub(claim.lockStart))
			o.CommitMS = ms(ended.Sub(callbackDone))
			o.PoolWaits = db.Stats().WaitCount - before.WaitCount
			if err := db.QueryRowContext(ctx, `SELECT status,dispatch_attempt,(SELECT count(*) FROM ride_driver_offers WHERE ride_id=$1) FROM rides WHERE id=$1`, id).Scan(&o.Status, &o.Generation, &o.Offers); err != nil {
				t.Fatal(err)
			}
			if tc.delay > 2*time.Second {
				if matchingErr == nil || o.Generation != 0 || o.TransactionMS > 2700 {
					t.Fatalf("unbounded failure: %+v", o)
				}
			} else if tc.action == "deadline" {
				if o.Status != "MATCHING_FAILED" || o.Offers != 0 {
					t.Fatalf("deadline state: %+v", o)
				}
			} else if matchingErr != nil {
				t.Fatal(matchingErr)
			}
			if tc.action == "cancel" && o.Status != "CANCELLED" {
				t.Fatalf("cancellation lost: %+v", o)
			}
			if tc.action == "deadline" {
				if err := db.QueryRowContext(ctx, `SELECT EXTRACT(EPOCH FROM updated_at-matching_deadline_at)*1000 FROM rides WHERE id=$1`, id).Scan(&o.DeadlineDelayMS); err != nil {
					t.Fatal(err)
				}
			}
			if tc.action == "grant" && o.Offers != 0 {
				t.Fatal("revoked grant offered")
			}
			if tc.action == "route" {
				if o.Offers != 1 {
					t.Fatalf("route committed before revocation should allow earlier offer: %+v", o)
				}
				if err := geoRouteRejected(ctx, db, id, driver); !errors.Is(err, ports.ErrAreaUnsupported) {
					t.Fatalf("accept after revocation: %v", err)
				}
			}
			// Direct engine fixture has no router cleanup; remove only this fixture's
			// persisted reservation owner, then await finite Redis pause recovery.
			var owner uuid.UUID
			if err := db.QueryRow(`SELECT reservation_owner FROM ride_driver_offers WHERE ride_id=$1 AND driver_id=$2`, id, driver).Scan(&owner); err == nil {
				_, _ = locker.Release(ctx, driver, owner)
			}
			if err := client.GetRaw().Ping(ctx).Err(); err != nil {
				t.Fatal(err)
			}
			observations = append(observations, o)
			b, _ := json.Marshal(o)
			t.Log(string(b))
		})
	}
	if path := os.Getenv("STAGE852D_CONTENTION_RESULT"); path != "" {
		b, err := json.MarshalIndent(observations, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func geoRouteRejected(ctx context.Context, db *sql.DB, id, driver uuid.UUID) error {
	return postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error {
		return newDispatchResponseService(db, postgres.NewRideRepository(db), postgres.NewDriverRepository(db)).HandleDriverAccepted(ctx, tx, id, driver)
	})
}
