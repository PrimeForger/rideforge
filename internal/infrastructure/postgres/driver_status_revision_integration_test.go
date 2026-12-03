//go:build integration

package postgres_test

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/driver"
	postgres "github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	redisinfra "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	_ "github.com/lib/pq"
)

func TestDriverStatusRevisionFencesDelayedOnlineProjection(t *testing.T) {
	dsn, addr := os.Getenv("POSTGRES_TEST_DSN"), os.Getenv("REDIS_TEST_ADDR")
	if dsn == "" || addr == "" {
		t.Fatal("POSTGRES_TEST_DSN and REDIS_TEST_ADDR are required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	rc, err := redisinfra.NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.GetRaw().Close()
	repo := postgres.NewDriverRepository(db)
	cache := redisinfra.NewDriverCache(rc, redisinfra.DriverCacheOptions{})
	d := driver.NewDriver()
	d.GoOnline()
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DELETE FROM drivers WHERE id = $1", d.ID)
		_, _ = rc.GetRaw().Del(context.Background(), "driver:"+d.ID.String()).Result()
	})
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.SaveTx(ctx, tx, d); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if d.StatusRevision != 1 {
		t.Fatalf("online revision=%d", d.StatusRevision)
	}
	if applied, err := cache.ApplyStatus(ctx, d.ID, "ONLINE", d.StatusRevision); err != nil || !applied {
		t.Fatalf("online projection=%t %v", applied, err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkDriverBusyTx(ctx, tx, d.ID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	current, err := repo.GetByID(ctx, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != driver.StatusBusy || current.StatusRevision != 2 {
		t.Fatalf("PG state=%s/%d", current.Status, current.StatusRevision)
	}
	if applied, err := cache.ApplyStatus(ctx, d.ID, "BUSY", current.StatusRevision); err != nil || !applied {
		t.Fatalf("busy projection=%t %v", applied, err)
	}
	if applied, err := cache.ApplyStatus(ctx, d.ID, "ONLINE", d.StatusRevision); err != nil || applied {
		t.Fatalf("old online event applied=%t %v", applied, err)
	}
	if got := rc.GetRaw().HGet(ctx, "driver:"+d.ID.String(), "status").Val(); got != "BUSY" {
		t.Fatalf("Redis status=%q", got)
	}
}
