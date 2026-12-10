package ports

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"
)

type DueOffer struct {
	RideID   uuid.UUID
	DriverID uuid.UUID
}

type OfferExpirationResult struct {
	Expired          bool
	Deadline         time.Time
	Generation       int
	EmitRetry        bool
	ReservationOwner uuid.UUID
	RetryDelay       time.Duration
}

type OfferExpirationRepository interface {
	FindMatchingDeadlines(context.Context, int) ([]uuid.UUID, error)
	ExpireMatchingDeadlineTx(context.Context, *sql.Tx, uuid.UUID) (bool, error)
	FindDue(ctx context.Context, limit int) ([]DueOffer, error)
	CountDue(ctx context.Context) (int64, error)
	ExpireDueTx(ctx context.Context, tx *sql.Tx, rideID, driverID uuid.UUID) (OfferExpirationResult, error)
}
