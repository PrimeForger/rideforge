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
	Expired    bool
	Deadline   time.Time
	Generation int
	EmitRetry  bool
}

type OfferExpirationRepository interface {
	FindDue(ctx context.Context, limit int) ([]DueOffer, error)
	CountDue(ctx context.Context) (int64, error)
	ExpireDueTx(ctx context.Context, tx *sql.Tx, rideID, driverID uuid.UUID) (OfferExpirationResult, error)
}
