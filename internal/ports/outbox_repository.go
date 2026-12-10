package ports

import (
	"context"
	"database/sql"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/google/uuid"
)

type OutboxClaim struct {
	Event            *outbox.Event
	Token            uuid.UUID
	PublicationOrder int64
	Attempts         int
	ClaimedUntil     time.Time
	Recovered        bool
	DueAgeSeconds    float64
}

type OutboxBacklog struct {
	Pending                  int64
	OldestAgeSeconds         float64
	EligiblePending          int64
	OldestEligibleAgeSeconds float64
}

type OutboxRepository interface {
	Insert(ctx context.Context, tx *sql.Tx, e *outbox.Event) error
	ClaimNext(ctx context.Context) (*OutboxClaim, error)
	MarkPublished(ctx context.Context, id, token uuid.UUID) (bool, error)
	ReleaseFailed(ctx context.Context, id, token uuid.UUID, backoff time.Duration) (bool, error)
	Backlog(ctx context.Context) (OutboxBacklog, error)
}
