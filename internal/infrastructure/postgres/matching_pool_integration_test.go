package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"strconv"
	"sync"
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
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type pooledAuthorizationDiscovery struct {
	ready   chan<- struct{}
	release <-chan struct{}
	driver  uuid.UUID
}

type poolProbeRefiner struct{}

func (poolProbeRefiner) Refine(_ context.Context, result search.Result, _ search.Request) (search.Result, error) {
	return result, nil
}

func (d pooledAuthorizationDiscovery) FindCandidates(ctx context.Context, req search.Request) (search.Result, error) {
	d.ready <- struct{}{}
	select {
	case <-d.release:
	case <-ctx.Done():
		return search.Result{}, ctx.Err()
	}
	_, err := req.CandidateFilter(ctx, []uuid.UUID{d.driver})
	return search.Result{Candidates: candidate.NewCollection(0)}, err
}

type poolObservation struct {
	Concurrency          int     `json:"component_matching_concurrency"`
	Connections          int     `json:"in_use_at_barrier"`
	WaitCount            int64   `json:"pool_wait_count_delta"`
	WaitMS               float64 `json:"pool_wait_duration_sum_ms"`
	ElapsedMS            float64 `json:"elapsed_ms"`
	Failures             int     `json:"infrastructure_failures"`
	CommittedGenerations int     `json:"committed_generations"`
}

func TestMatchingPoolPressureIndependentRides(t *testing.T) {
	var observations []poolObservation
	for _, concurrency := range []int{2, 10} {
		t.Run(strconv.Itoa(concurrency), func(t *testing.T) {
			db, _, drivers := dispatchTestDB(t)
			db.SetMaxOpenConns(10)
			db.SetMaxIdleConns(5)
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			driver := uuid.New()
			insertDispatchDriver(t, db, driver, "ONLINE")
			ids := make([]uuid.UUID, concurrency)
			for i := range ids {
				ids[i] = uuid.New()
				insertDispatchRide(t, db, ids[i], ride.StatusMatching, nil)
			}
			ready, release := make(chan struct{}, concurrency), make(chan struct{})
			// Spatial refinement is deliberately bypassed to isolate the real
			// pooled authorization read inside independent ride transactions.
			discovery := strategy.NewFallbackStrategy(nil, pooledAuthorizationDiscovery{ready, release, driver}, poolProbeRefiner{}, search.Limits{Timeout: 2 * time.Second})
			geo := postgres.NewPostGISResolver(db)
			cfg := config.Load()
			engine := application.NewMatchingEngine(drivers, dispatchTestLocker{}, postgres.NewOutboxRepository(db), geo, postgres.NewServiceAreaPolicyRepository(geo), postgres.NewDriverAuthorizationRepository(db), discovery, outcomePipeline{}, cfg, matching.NewRetryPolicy(cfg.MatchingRetry), zap.NewNop())
			before := db.Stats()
			start := time.Now()
			errs := make(chan error, concurrency)
			var wg sync.WaitGroup
			for _, id := range ids {
				wg.Add(1)
				go func(id uuid.UUID) {
					defer wg.Done()
					errs <- postgres.NewTxManager(db).WithinTx(ctx, func(tx *sql.Tx) error { return engine.HandleMatchingStarted(ctx, tx, id, 0) })
				}(id)
			}
			for range ids {
				select {
				case <-ready:
				case <-ctx.Done():
					close(release)
					wg.Wait()
					t.Fatal(ctx.Err())
				}
			}
			o := poolObservation{Concurrency: concurrency, Connections: db.Stats().InUse}
			close(release)
			wg.Wait()
			close(errs)
			for err := range errs {
				if err != nil {
					o.Failures++
				}
			}
			o.ElapsedMS = ms(time.Since(start))
			o.WaitCount = db.Stats().WaitCount - before.WaitCount
			o.WaitMS = ms(db.Stats().WaitDuration - before.WaitDuration)
			for _, id := range ids {
				var g int
				if err := db.QueryRow(`SELECT dispatch_attempt FROM rides WHERE id=$1`, id).Scan(&g); err != nil {
					t.Fatal(err)
				}
				if g < 0 || g > 1 {
					t.Fatalf("extra generation %d", g)
				}
				o.CommittedGenerations += g
			}
			if concurrency == 2 && (o.Failures != 0 || o.CommittedGenerations != 2 || o.WaitCount != 0) {
				t.Fatalf("low concurrency failed: %+v", o)
			}
			if concurrency == 10 && (o.WaitCount == 0 || o.Failures == 0 || o.ElapsedMS > 5000) {
				t.Fatalf("expected bounded saturation not reproduced: %+v", o)
			}
			observations = append(observations, o)
			b, _ := json.Marshal(o)
			t.Log(string(b))
		})
	}
	if path := os.Getenv("STAGE852D_POOL_RESULT"); path != "" {
		b, err := json.MarshalIndent(observations, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
