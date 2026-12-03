//go:build integration

package postgres_test

import (
	"context"
	"database/sql"
	"os"
	"sync"
	"testing"
	"time"

	postgres "github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
)

func TestConcurrentHeartbeatOfflineOnlyChangesOnlineOnce(t *testing.T) {
	dsn := os.Getenv("POSTGRES_TEST_DSN")
	if dsn == "" {
		t.Fatal("POSTGRES_TEST_DSN is required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	id := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO drivers (id, status, status_revision) VALUES ($1, 'ONLINE', 1)`, id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = db.ExecContext(context.Background(), `DELETE FROM drivers WHERE id=$1`, id) })
	repo := postgres.NewDriverRepository(db)
	var wg sync.WaitGroup
	results := make(chan bool, 2)
	errors := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tx, err := db.BeginTx(ctx, nil)
			if err != nil {
				errors <- err
				return
			}
			defer tx.Rollback()
			changed, err := repo.MarkOfflineIfOnlineTx(ctx, tx, id)
			if err == nil {
				err = tx.Commit()
			}
			results <- changed
			errors <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errors)
	changedCount := 0
	for err := range errors {
		if err != nil {
			t.Fatal(err)
		}
	}
	for changed := range results {
		if changed {
			changedCount++
		}
	}
	if changedCount != 1 {
		t.Fatalf("offline transitions = %d, want one", changedCount)
	}
	var status string
	var revision int64
	if err := db.QueryRowContext(ctx, `SELECT status, status_revision FROM drivers WHERE id=$1`, id).Scan(&status, &revision); err != nil {
		t.Fatal(err)
	}
	if status != "OFFLINE" || revision != 2 {
		t.Fatalf("driver = %s/%d", status, revision)
	}
	if _, err := db.ExecContext(ctx, `UPDATE drivers SET status='BUSY', status_revision=3 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := repo.MarkOfflineIfOnlineTx(ctx, tx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("BUSY driver was marked offline")
	}
}
