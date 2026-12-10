package postgres_test

import (
	"context"
	"database/sql"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/application"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/candidate"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/candidate/pipeline"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/ashadashraf/ride-hail-app/internal/application/matching"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	redisadapter "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type outcomeCandidates struct {
	ids   []uuid.UUID
	index int
}

func (s *outcomeCandidates) Next() (*candidate.Candidate, bool) {
	if s.index == len(s.ids) {
		return nil, false
	}
	id := s.ids[s.index]
	s.index++
	return &candidate.Candidate{ID: id}, true
}

type outcomeDiscovery struct{}

func (outcomeDiscovery) FindCandidates(context.Context, search.Request) (search.Result, error) {
	return search.Result{Candidates: candidate.NewCollection(0)}, nil
}

type outcomePipeline struct{ ids []uuid.UUID }

func (p outcomePipeline) Execute(_ context.Context, c *pipeline.Context, _ *candidate.Collection) error {
	c.Result.Candidates = &outcomeCandidates{ids: p.ids}
	c.Result.RankedCandidates = len(p.ids)
	c.Result.LoadedCandidates = len(p.ids)
	return nil
}

func TestMatchingOutcomeDurableRetryAndTerminal(t *testing.T) {
	db, _, drivers := dispatchTestDB(t)
	ctx := context.Background()
	id := uuid.New()
	insertDispatchRide(t, db, id, ride.StatusMatching, nil)
	geography := postgres.NewPostGISResolver(db)
	cfg := &config.Config{MaxDriverAttempts: 2}
	engine := application.NewMatchingEngine(drivers, dispatchTestLocker{}, postgres.NewOutboxRepository(db), geography, postgres.NewServiceAreaPolicyRepository(geography), postgres.NewDriverAuthorizationRepository(db), outcomeDiscovery{}, outcomePipeline{}, cfg, matching.NewRetryPolicy(cfg.MatchingRetry), zap.NewNop())
	run := func(expected int) {
		t.Helper()
		err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error { return engine.HandleMatchingStarted(ctx, tx, id, expected) })
		if err != nil {
			t.Fatal(err)
		}
	}
	run(0)
	var status string
	var generation, count int
	var delay float64
	if err := db.QueryRow(`SELECT status,dispatch_attempt FROM rides WHERE id=$1`, id).Scan(&status, &generation); err != nil {
		t.Fatal(err)
	}
	if status != "MATCHING" || generation != 1 {
		t.Fatalf("first outcome %s/%d", status, generation)
	}
	if err := db.QueryRow(`SELECT count(*),min(EXTRACT(EPOCH FROM next_attempt_at-clock_timestamp())) FROM outbox_events WHERE aggregate_id=$1 AND event_type='matching.retry'`, id).Scan(&count, &delay); err != nil {
		t.Fatal(err)
	}
	if count != 1 || delay < 9 {
		t.Fatalf("retry count=%d delay=%v", count, delay)
	}
	run(0) // Different event, same stale generation cannot create effective work.
	rollbackTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := engine.HandleMatchingStarted(ctx, rollbackTx, id, 1); err != nil {
		_ = rollbackTx.Rollback()
		t.Fatal(err)
	}
	if err := rollbackTx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='ride.matching_failed'`, id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("rolled-back terminal outcome survived")
	}
	run(1)
	run(2)
	run(3)
	run(4)
	run(4)
	if err := db.QueryRow(`SELECT status,dispatch_attempt FROM rides WHERE id=$1`, id).Scan(&status, &generation); err != nil {
		t.Fatal(err)
	}
	if status != "MATCHING_FAILED" || generation != 5 {
		t.Fatalf("terminal outcome %s/%d", status, generation)
	}
	if err := db.QueryRow(`SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='ride.matching_failed'`, id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("terminal events=%d", count)
	}
	id = uuid.New()
	insertDispatchRide(t, db, id, ride.StatusMatching, nil)
	run(0)
	if _, err := db.Exec(`UPDATE rides SET status='CANCELLED',version=version+1 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	run(1)
	if err := db.QueryRow(`SELECT status,dispatch_attempt FROM rides WHERE id=$1`, id).Scan(&status, &generation); err != nil {
		t.Fatal(err)
	}
	if status != "CANCELLED" || generation != 1 {
		t.Fatalf("delayed retry restarted cancellation: %s/%d", status, generation)
	}
}

func TestMatchingContinuesAfterRealReservationConflict(t *testing.T) {
	db, _, drivers := dispatchTestDB(t)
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
	locker := redisadapter.NewRedisDriverLocker(client, redisadapter.DriverLockerOptions{LockTTL: time.Minute})
	ctx := context.Background()
	id, a, b := uuid.New(), uuid.New(), uuid.New()
	insertDispatchRide(t, db, id, ride.StatusMatching, nil)
	insertDispatchDriver(t, db, a, "ONLINE")
	insertDispatchDriver(t, db, b, "ONLINE")
	winner := uuid.New()
	if ok, err := locker.Reserve(ctx, a, winner); err != nil || !ok {
		t.Fatalf("reserve A %v/%v", ok, err)
	}
	defer locker.Release(ctx, a, winner)
	geography := postgres.NewPostGISResolver(db)
	cfg := config.Load()
	engine := application.NewMatchingEngine(drivers, locker, postgres.NewOutboxRepository(db), geography, postgres.NewServiceAreaPolicyRepository(geography), postgres.NewDriverAuthorizationRepository(db), outcomeDiscovery{}, outcomePipeline{ids: []uuid.UUID{a, b}}, cfg, matching.NewRetryPolicy(cfg.MatchingRetry), zap.NewNop())
	if err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error { return engine.HandleMatchingStarted(ctx, tx, id, 0) }); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM ride_driver_offers WHERE ride_id=$1 AND driver_id=$2 AND status='OFFERED'`, id, b).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("B did not receive an authoritative offer")
	}
	if err := db.QueryRow(`SELECT count(*) FROM ride_driver_offers WHERE ride_id=$1 AND driver_id=$2`, id, a).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("A received conflicting offer")
	}
	// Two independent ride transactions compete for one preferred driver.
	c, d := uuid.New(), uuid.New()
	insertDispatchDriver(t, db, c, "ONLINE")
	insertDispatchDriver(t, db, d, "ONLINE")
	left, right := uuid.New(), uuid.New()
	insertDispatchRide(t, db, left, ride.StatusMatching, nil)
	insertDispatchRide(t, db, right, ride.StatusMatching, nil)
	cfg.MatchingRetry.BaseOfferBatchSize = 1
	cfg.MatchingRetry.MaxOfferBatchSize = 1
	concurrent := application.NewMatchingEngine(drivers, locker, postgres.NewOutboxRepository(db), geography, postgres.NewServiceAreaPolicyRepository(geography), postgres.NewDriverAuthorizationRepository(db), outcomeDiscovery{}, outcomePipeline{ids: []uuid.UUID{c, d}}, cfg, matching.NewRetryPolicy(cfg.MatchingRetry), zap.NewNop())
	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, rideID := range []uuid.UUID{left, right} {
		wg.Add(1)
		go func(rideID uuid.UUID) {
			defer wg.Done()
			<-start
			errs <- postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error { return concurrent.HandleMatchingStarted(ctx, tx, rideID, 0) })
		}(rideID)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var distinct int
	if err := db.QueryRow(`SELECT count(*),count(DISTINCT driver_id) FROM ride_driver_offers WHERE ride_id IN ($1,$2)`, left, right).Scan(&count, &distinct); err != nil {
		t.Fatal(err)
	}
	if count != 2 || distinct != 2 {
		t.Fatalf("competing transactions: offers=%d distinct drivers=%d", count, distinct)
	}
	if err := client.GetRaw().Close(); err != nil {
		t.Fatal(err)
	}
	failedRide := uuid.New()
	insertDispatchRide(t, db, failedRide, ride.StatusMatching, nil)
	if err := postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error { return concurrent.HandleMatchingStarted(ctx, tx, failedRide, 0) }); err == nil {
		t.Fatal("Redis failure was converted to a business outcome")
	}
	var state string
	var generation int
	if err := db.QueryRow(`SELECT status,dispatch_attempt FROM rides WHERE id=$1`, failedRide).Scan(&state, &generation); err != nil {
		t.Fatal(err)
	}
	if state != "MATCHING" || generation != 0 {
		t.Fatalf("failed dependency advanced state: %s/%d", state, generation)
	}
}
