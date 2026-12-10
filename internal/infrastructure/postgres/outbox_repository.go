package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type OutboxRepository struct {
	db *sql.DB
}

func NewOutboxRepository(db *sql.DB) *OutboxRepository {
	return &OutboxRepository{db: db}
}

func (o *OutboxRepository) Insert(ctx context.Context, tx *sql.Tx, e *outbox.Event) error {
	if e == nil || e.AggregateID == uuid.Nil {
		return errors.New("outbox event requires an aggregate ID")
	}
	if e.Delay < 0 || e.Delay > time.Minute {
		return errors.New("outbox initial delay must be between zero and one minute")
	}
	// Serialize insert and commit order for one aggregate before PostgreSQL
	// allocates publication_order. Hash collisions only reduce concurrency.
	if _, err := tx.ExecContext(ctx, outboxLockAggregate, e.AggregateID); err != nil {
		return fmt.Errorf("lock outbox aggregate: %w", err)
	}
	if _, err := tx.ExecContext(ctx, outboxInsert,
		e.ID, e.AggregateID, e.EventType, e.Payload, e.CreatedAt, e.Published, e.ProcessedAt, e.Delay.Milliseconds(),
	); err != nil {
		return fmt.Errorf("insert outbox event: %w", err)
	}
	return nil
}

func (o *OutboxRepository) ClaimNext(ctx context.Context) (*ports.OutboxClaim, error) {
	token := uuid.New()
	claim := &ports.OutboxClaim{Event: &outbox.Event{Published: false}}
	err := o.db.QueryRowContext(ctx, outboxClaimNext, token).Scan(
		&claim.Event.ID, &claim.Event.AggregateID, &claim.Event.EventType,
		&claim.Event.Payload, &claim.Event.CreatedAt, &claim.PublicationOrder,
		&claim.Token, &claim.ClaimedUntil, &claim.Attempts, &claim.Recovered, &claim.DueAgeSeconds,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim next outbox event: %w", err)
	}
	return claim, nil
}

func (o *OutboxRepository) MarkPublished(ctx context.Context, id, token uuid.UUID) (bool, error) {
	result, err := o.db.ExecContext(ctx, outboxMarkPublished, id, token)
	if err != nil {
		return false, fmt.Errorf("finalize outbox event: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count finalized outbox rows: %w", err)
	}
	return count == 1, nil
}

func (o *OutboxRepository) ReleaseFailed(ctx context.Context, id, token uuid.UUID, backoff time.Duration) (bool, error) {
	if backoff < 0 || backoff > time.Minute {
		return false, errors.New("outbox retry backoff must be between zero and one minute")
	}
	result, err := o.db.ExecContext(ctx, outboxReleaseFailed, id, token, backoff.Milliseconds())
	if err != nil {
		return false, fmt.Errorf("release failed outbox claim: %w", err)
	}
	count, err := result.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("count released outbox rows: %w", err)
	}
	return count == 1, nil
}

func (o *OutboxRepository) Backlog(ctx context.Context) (ports.OutboxBacklog, error) {
	var stats ports.OutboxBacklog
	if err := o.db.QueryRowContext(ctx, outboxBacklogStats).Scan(&stats.Pending, &stats.OldestAgeSeconds, &stats.EligiblePending, &stats.OldestEligibleAgeSeconds); err != nil {
		return stats, fmt.Errorf("read outbox backlog: %w", err)
	}
	return stats, nil
}
