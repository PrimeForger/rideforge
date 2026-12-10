package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/lib/pq"
)

func TestTransactionManagerCommitErrorPreservesUnknownAndCause(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	err := postgres.NewTxManager(db).WithinTx(context.Background(), func(tx *sql.Tx) error {
		// A deferred constraint fails at COMMIT, after the callback succeeded.
		_, err := tx.Exec(`CREATE TEMP TABLE commit_failure_probe (id int UNIQUE DEFERRABLE INITIALLY DEFERRED) ON COMMIT DROP`)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO commit_failure_probe VALUES (1),(1)`)
		return err
	})
	var cause *pq.Error
	if !errors.Is(err, ports.ErrTransactionOutcomeUnknown) || !errors.As(err, &cause) || cause.Code != "23505" {
		t.Fatalf("commit error lost classification/cause: %v", err)
	}
	// Conservatively retaining a reservation on a known server rejection is
	// bounded by TTL and preferable to misclassifying acknowledgement loss.
}
