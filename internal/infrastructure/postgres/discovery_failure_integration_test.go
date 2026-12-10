package postgres_test

import (
	"context"
	"database/sql"
	"os"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/application"
	"github.com/ashadashraf/ride-hail-app/internal/application/dispatch/discovery/search"
	"github.com/ashadashraf/ride-hail-app/internal/application/matching"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type authorizationProbeDiscovery struct{}

func (authorizationProbeDiscovery) FindCandidates(ctx context.Context, req search.Request) (search.Result, error) {
	_, err := req.CandidateFilter(ctx, []uuid.UUID{uuid.New()})
	return search.Result{}, err
}
func TestDiscoveryAuthorizationDatabaseFailureRollsBackAttempt(t *testing.T) {
	db, _, drivers := dispatchTestDB(t)
	ctx := context.Background()
	id := uuid.New()
	insertDispatchRide(t, db, id, ride.StatusMatching, nil)
	dependency, err := postgres.NewDB(ctx, os.Getenv("RIDEFORGE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	if err := dependency.Close(); err != nil {
		t.Fatal(err)
	}
	geography := postgres.NewPostGISResolver(db)
	cfg := &config.Config{}
	engine := application.NewMatchingEngine(drivers, dispatchTestLocker{}, postgres.NewOutboxRepository(db), geography, postgres.NewServiceAreaPolicyRepository(geography), postgres.NewDriverAuthorizationRepository(dependency), authorizationProbeDiscovery{}, outcomePipeline{}, cfg, matching.NewRetryPolicy(cfg.MatchingRetry), zap.NewNop())
	err = postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error { return engine.HandleMatchingStarted(ctx, tx, id, 0) })
	if err == nil {
		t.Fatal("failed authorization dependency became business no supply")
	}
	var generation, offers, events int
	if err := db.QueryRow(`SELECT dispatch_attempt,(SELECT count(*) FROM ride_driver_offers WHERE ride_id=r.id),(SELECT count(*) FROM outbox_events WHERE aggregate_id=r.id) FROM rides r WHERE id=$1`, id).Scan(&generation, &offers, &events); err != nil {
		t.Fatal(err)
	}
	if generation != 0 || offers != 0 || events != 0 {
		t.Fatalf("failed search persisted business outcome: generation=%d offers=%d events=%d", generation, offers, events)
	}
}
