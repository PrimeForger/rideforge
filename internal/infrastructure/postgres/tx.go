package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
)

var _ ports.TransactionManager = (*TxManager)(nil)

type TxManager struct {
	db *sql.DB
}

func NewTxManager(db *sql.DB) *TxManager {
	return &TxManager{db: db}
}

func (t *TxManager) WithinTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := t.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	started := time.Now()
	outcome := "committed"
	defer func() {
		observability.PostgresTransactionDurationSeconds.WithLabelValues(outcome).Observe(time.Since(started).Seconds())
	}()

	if err := fn(tx); err != nil {
		outcome = "rolled_back"
		_ = tx.Rollback()
		return err
	}

	if err := tx.Commit(); err != nil {
		outcome = "commit_error"
		// A lost acknowledgement cannot prove rollback. Retrying the event is
		// safe through its transactional marker; releasing advisory reservations
		// here could invalidate an offer that actually committed.
		return fmt.Errorf("%w: commit: %w", ports.ErrTransactionOutcomeUnknown, err)
	}
	return nil
}
