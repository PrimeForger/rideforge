//go:build integration

package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	applicationdemand "github.com/ashadashraf/ride-hail-app/internal/application/demand"
	applicationlocation "github.com/ashadashraf/ride-hail-app/internal/application/location"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
	postgres "github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	redisinfra "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

func stage83CDeps(t *testing.T) (*sql.DB, *redisinfra.Client, context.Context) {
	t.Helper()
	dsn, addr := os.Getenv("POSTGRES_TEST_DSN"), os.Getenv("REDIS_TEST_ADDR")
	if dsn == "" || addr == "" {
		t.Fatal("POSTGRES_TEST_DSN and REDIS_TEST_ADDR are required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	rc, err := redisinfra.NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rc.GetRaw().Close() })
	return db, rc, ctx
}

func TestStage83CCrossStoreDriverRecovery(t *testing.T) {
	db, rc, ctx := stage83CDeps(t)
	id := uuid.New()
	_, err := db.ExecContext(ctx, `INSERT INTO drivers (id, status, status_revision, lat, lng) VALUES ($1, 'ONLINE', 1, 9.9, 76.2)`, id)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.ExecContext(context.Background(), `DELETE FROM drivers WHERE id=$1`, id)
		rc.GetRaw().Del(context.Background(), "driver:"+id.String(), "driver:heartbeat:"+id.String(), "driver:h3_cell:"+id.String(), "driver:location_session:"+id.String()).Err()
		rc.GetRaw().ZRem(context.Background(), "drivers:geo", id.String()).Err()
		rc.GetRaw().SRem(context.Background(), "drivers:online", id.String()).Err()
	})
	repo := postgres.NewDriverRepository(db)
	cache := redisinfra.NewDriverCache(rc, redisinfra.DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	h3 := geo.NewH3Service(8, 1)
	workerA := applicationlocation.NewH3RecoveryService(repo, h3, cache, nil)
	workerB := applicationlocation.NewH3RecoveryService(repo, h3, cache, nil)
	if _, err := workerA.RebuildIndex(ctx); err != nil {
		t.Fatal(err)
	}
	if rc.GetRaw().ZScore(ctx, "drivers:geo", id.String()).Err() == nil {
		t.Fatal("historical PostgreSQL GPS became discoverable")
	}
	if rc.GetRaw().SIsMember(ctx, "drivers:online", id.String()).Val() {
		t.Fatal("driver without accepted location entered live-online set")
	}
	session := redisinfra.DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	if err := redisinfra.NewDriverSessionRegistry(rc, time.Minute).RegisterLocation(ctx, id, session); err != nil {
		t.Fatal(err)
	}
	cell, err := h3.CellForLocation(9.9, 76.2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cache.ApplyLocation(ctx, id, session, 1, 9.9, 76.2, 5, 0, 0, cell, 90); err != nil {
		t.Fatal(err)
	}
	rc.GetRaw().SRem(ctx, "drivers:h3:"+cell, id.String())
	rc.GetRaw().ZRem(ctx, "drivers:geo", id.String())
	var wg sync.WaitGroup
	wg.Add(2)
	errs := make(chan error, 2)
	go func() { defer wg.Done(); _, err := workerA.RebuildIndex(ctx); errs <- err }()
	go func() { defer wg.Done(); _, err := workerB.RebuildIndex(ctx); errs <- err }()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if !rc.GetRaw().SIsMember(ctx, "drivers:h3:"+cell, id.String()).Val() {
		t.Fatal("missing repaired H3")
	}
	if rc.GetRaw().ZScore(ctx, "drivers:geo", id.String()).Err() != nil {
		t.Fatal("missing repaired GEO")
	}
	if _, err := db.ExecContext(ctx, `UPDATE drivers SET status='BUSY', status_revision=2 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := workerA.RebuildIndex(ctx); err != nil {
		t.Fatal(err)
	}
	if got := rc.GetRaw().HGet(ctx, "driver:"+id.String(), "status").Val(); got != "BUSY" {
		t.Fatalf("status=%s", got)
	}
	if rc.GetRaw().ZScore(ctx, "drivers:geo", id.String()).Err() == nil {
		t.Fatal("BUSY driver remains in GEO")
	}
	if applied, err := cache.ApplyStatus(ctx, id, "ONLINE", 1); err != nil || applied {
		t.Fatalf("stale ONLINE applied=%t err=%v", applied, err)
	}
}

func TestStage83CCrossStoreDemandRecovery(t *testing.T) {
	db, rc, ctx := stage83CDeps(t)
	id := uuid.New()
	_, err := db.ExecContext(ctx, `INSERT INTO rides (id, rider_id, pickup_latitude, pickup_longitude, status, version, created_at, updated_at)
		VALUES ($1, $2, 9.9, 76.2, 'REQUESTED', 1, now(), now())`, id, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	h3 := geo.NewH3Service(8, 1)
	cell, err := h3.CellForLocation(9.9, 76.2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.ExecContext(context.Background(), `DELETE FROM rides WHERE id=$1`, id)
		rc.GetRaw().Del(context.Background(), "demand:ride:"+id.String(), "demand:h3:"+cell+":rides").Err()
		rc.GetRaw().SRem(context.Background(), "demand:rides", id.String()).Err()
		rc.GetRaw().SRem(context.Background(), "demand:h3:cells", cell).Err()
	})
	store := redisinfra.NewRedisDemandStore(rc, redisinfra.DemandStoreOptions{DemandTTL: time.Minute})
	repo := postgres.NewRideRepository(db)
	a := applicationdemand.NewDemandRecoveryService(repo, h3, store, nil)
	b := applicationdemand.NewDemandRecoveryService(repo, h3, store, nil)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() { defer wg.Done(); _, err := a.RebuildDemand(ctx); errs <- err }()
	go func() { defer wg.Done(); _, err := b.RebuildDemand(ctx); errs <- err }()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if count, err := store.GetCellDemand(ctx, cell); err != nil || count != 1 {
		t.Fatalf("active demand=%d err=%v", count, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE rides SET status='CANCELLED', version=2, updated_at=now() WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := b.RebuildDemand(ctx); err != nil {
		t.Fatal(err)
	}
	if count, err := store.GetCellDemand(ctx, cell); err != nil || count != 0 {
		t.Fatalf("terminal demand=%d err=%v", count, err)
	}
	if applied, err := store.ProjectRideDemand(ctx, id, 1, cell, true); err != nil || applied {
		t.Fatalf("stale demand applied=%t err=%v", applied, err)
	}
}

// Run with RIDEFORGE_RESTART_PHASE=prepare, restart the disposable Redis
// container, then run with RIDEFORGE_RESTART_PHASE=verify. The two separate test
// processes prove that recovery does not rely on process-local memory.
func TestStage83CRedisRestartPhased(t *testing.T) {
	phase := os.Getenv("RIDEFORGE_RESTART_PHASE")
	if phase == "" {
		t.Skip("restart phase is run by the integration harness")
	}
	db, rc, ctx := stage83CDeps(t)
	driverID := uuid.MustParse("db83c000-0000-4000-8000-000000000001")
	rideID := uuid.MustParse("db83c000-0000-4000-8000-000000000002")
	h3 := geo.NewH3Service(8, 1)
	cell, err := h3.CellForLocation(9.9, 76.2)
	if err != nil {
		t.Fatal(err)
	}
	cache := redisinfra.NewDriverCache(rc, redisinfra.DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	store := redisinfra.NewRedisDemandStore(rc, redisinfra.DemandStoreOptions{DemandTTL: time.Minute})
	switch phase {
	case "prepare":
		if _, err := db.ExecContext(ctx, `INSERT INTO drivers (id,status,status_revision) VALUES ($1,'ONLINE',1) ON CONFLICT (id) DO UPDATE SET status='ONLINE',status_revision=1`, driverID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO rides (id,rider_id,pickup_latitude,pickup_longitude,status,version,created_at,updated_at)
			VALUES ($1,$2,9.9,76.2,'REQUESTED',1,now(),now()) ON CONFLICT (id) DO UPDATE SET status='REQUESTED',version=1`, rideID, uuid.New()); err != nil {
			t.Fatal(err)
		}
		if _, err := cache.ApplyStatus(ctx, driverID, "ONLINE", 1); err != nil {
			t.Fatal(err)
		}
		session := redisinfra.DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
		if err := redisinfra.NewDriverSessionRegistry(rc, time.Minute).RegisterLocation(ctx, driverID, session); err != nil {
			t.Fatal(err)
		}
		if _, err := cache.ApplyLocation(ctx, driverID, session, 1, 9.9, 76.2, 5, 0, 0, cell, 90); err != nil {
			t.Fatal(err)
		}
		if _, err := store.ProjectRideDemand(ctx, rideID, 1, cell, true); err != nil {
			t.Fatal(err)
		}
	case "verify":
		defer db.ExecContext(context.Background(), `DELETE FROM rides WHERE id=$1`, rideID)
		defer db.ExecContext(context.Background(), `DELETE FROM drivers WHERE id=$1`, driverID)
		defer rc.GetRaw().Del(context.Background(), "demand:ride:"+rideID.String(), "demand:h3:"+cell+":rides").Err()
		defer rc.GetRaw().SRem(context.Background(), "demand:rides", rideID.String()).Err()
		defer rc.GetRaw().SRem(context.Background(), "demand:h3:cells", cell).Err()
		if rc.GetRaw().Exists(ctx, "driver:location_session:"+driverID.String()).Val() != 0 {
			t.Fatal("Redis session survived restart unexpectedly")
		}
		driverRecovery := applicationlocation.NewH3RecoveryService(postgres.NewDriverRepository(db), h3, cache, nil)
		if _, err := driverRecovery.RebuildIndex(ctx); err != nil {
			t.Fatal(err)
		}
		if rc.GetRaw().ZScore(ctx, "drivers:geo", driverID.String()).Err() == nil {
			t.Fatal("driver GEO restored without fresh GPS")
		}
		if rc.GetRaw().SIsMember(ctx, "drivers:online", driverID.String()).Val() {
			t.Fatal("driver without GPS entered live-online set")
		}
		if rc.GetRaw().SIsMember(ctx, "drivers:h3:"+cell, driverID.String()).Val() {
			t.Fatal("driver H3 restored without fresh GPS")
		}
		demandRecovery := applicationdemand.NewDemandRecoveryService(postgres.NewRideRepository(db), h3, store, nil)
		if _, err := demandRecovery.RebuildDemand(ctx); err != nil {
			t.Fatal(err)
		}
		if count, err := store.GetCellDemand(ctx, cell); err != nil || count != 1 {
			t.Fatalf("demand after restart=%d err=%v", count, err)
		}
	default:
		t.Fatalf("unknown restart phase %q", phase)
	}
}

func TestStage83CWorkerChild(t *testing.T) {
	mode := os.Getenv("RIDEFORGE_CHILD_RECOVERY")
	if mode == "" {
		t.Skip("subprocess helper")
	}
	if mode == "crash_before" {
		os.Exit(17)
	}
	db, rc, ctx := stage83CDeps(t)
	h3 := geo.NewH3Service(8, 1)
	cache := redisinfra.NewDriverCache(rc, redisinfra.DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	store := redisinfra.NewRedisDemandStore(rc, redisinfra.DemandStoreOptions{DemandTTL: time.Minute})
	if _, err := applicationlocation.NewH3RecoveryService(postgres.NewDriverRepository(db), h3, cache, nil).RebuildIndex(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := applicationdemand.NewDemandRecoveryService(postgres.NewRideRepository(db), h3, store, nil).RebuildDemand(ctx); err != nil {
		t.Fatal(err)
	}
	if mode == "crash_after" {
		os.Exit(17)
	}
}

func TestStage83CIndependentWorkerProcessesAndCrashRetry(t *testing.T) {
	db, rc, ctx := stage83CDeps(t)
	rideID := uuid.New()
	_, err := db.ExecContext(ctx, `INSERT INTO rides (id,rider_id,pickup_latitude,pickup_longitude,status,version,created_at,updated_at)
		VALUES ($1,$2,9.9,76.2,'REQUESTED',1,now(),now())`, rideID, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	h3 := geo.NewH3Service(8, 1)
	cell, err := h3.CellForLocation(9.9, 76.2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.ExecContext(context.Background(), `DELETE FROM rides WHERE id=$1`, rideID)
		rc.GetRaw().Del(context.Background(), "demand:ride:"+rideID.String(), "demand:h3:"+cell+":rides").Err()
		rc.GetRaw().SRem(context.Background(), "demand:rides", rideID.String()).Err()
		rc.GetRaw().SRem(context.Background(), "demand:h3:cells", cell).Err()
	})
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	runChild := func(mode string) error {
		cmd := exec.Command(binary, "-test.run=^TestStage83CWorkerChild$", "-test.count=1")
		cmd.Env = append(os.Environ(), "RIDEFORGE_CHILD_RECOVERY="+mode)
		out, err := cmd.CombinedOutput()
		if mode == "run" && err != nil {
			return fmt.Errorf("worker subprocess failed: %w: %s", err, out)
		}
		if mode != "run" && err == nil {
			return fmt.Errorf("crash injection did not exit: %s", out)
		}
		return nil
	}
	if err := runChild("crash_before"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); errs <- runChild("run") }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	store := redisinfra.NewRedisDemandStore(rc, redisinfra.DemandStoreOptions{DemandTTL: time.Minute})
	if count, err := store.GetCellDemand(ctx, cell); err != nil || count != 1 {
		t.Fatalf("two-worker demand=%d err=%v", count, err)
	}
	if err := runChild("crash_after"); err != nil {
		t.Fatal(err)
	}
	if err := runChild("run"); err != nil {
		t.Fatal(err)
	}
	if count, err := store.GetCellDemand(ctx, cell); err != nil || count != 1 {
		t.Fatalf("retry demand=%d err=%v", count, err)
	}
}

func TestStage83CDependencyOutagesAreRetryable(t *testing.T) {
	db, rc, ctx := stage83CDeps(t)
	id := uuid.New()
	_, err := db.ExecContext(ctx, `INSERT INTO rides (id,rider_id,pickup_latitude,pickup_longitude,status,version,created_at,updated_at)
		VALUES ($1,$2,9.9,76.2,'REQUESTED',1,now(),now())`, id, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	h3 := geo.NewH3Service(8, 1)
	cell, err := h3.CellForLocation(9.9, 76.2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.ExecContext(context.Background(), `DELETE FROM rides WHERE id=$1`, id)
		rc.GetRaw().Del(context.Background(), "demand:ride:"+id.String(), "demand:h3:"+cell+":rides").Err()
		rc.GetRaw().SRem(context.Background(), "demand:rides", id.String()).Err()
		rc.GetRaw().SRem(context.Background(), "demand:h3:cells", cell).Err()
	})
	repo := postgres.NewRideRepository(db)
	badClient, err := redisinfra.NewClient(os.Getenv("REDIS_TEST_ADDR"))
	if err != nil {
		t.Fatal(err)
	}
	_ = badClient.GetRaw().Close()
	badStore := redisinfra.NewRedisDemandStore(badClient, redisinfra.DemandStoreOptions{DemandTTL: time.Minute})
	shortCtx, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer cancel()
	if _, err := applicationdemand.NewDemandRecoveryService(repo, h3, badStore, nil).RebuildDemand(shortCtx); err == nil {
		t.Fatal("Redis outage reported successful recovery")
	}
	store := redisinfra.NewRedisDemandStore(rc, redisinfra.DemandStoreOptions{DemandTTL: time.Minute})
	if count, err := store.GetCellDemand(ctx, cell); err != nil || count != 0 {
		t.Fatalf("outage changed Redis demand=%d err=%v", count, err)
	}
	if _, err := applicationdemand.NewDemandRecoveryService(repo, h3, store, nil).RebuildDemand(ctx); err != nil {
		t.Fatalf("retry after Redis recovery: %v", err)
	}
	if count, err := store.GetCellDemand(ctx, cell); err != nil || count != 1 {
		t.Fatalf("retry demand=%d err=%v", count, err)
	}
	closedDB, err := sql.Open("postgres", os.Getenv("POSTGRES_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	_ = closedDB.Close()
	if _, err := applicationdemand.NewDemandRecoveryService(postgres.NewRideRepository(closedDB), h3, store, nil).RebuildDemand(ctx); err == nil {
		t.Fatal("PostgreSQL outage reported successful recovery")
	}
}
