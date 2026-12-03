package ports

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// EligibleOffer is a current, unexpired PostgreSQL offer. Redis delivery state
// does not affect its eligibility.
type EligibleOffer struct {
	RideID     uuid.UUID
	DriverID   uuid.UUID
	Generation int
	ExpiresAt  time.Time
}

type OfferDeliveryReader interface {
	GetEligible(ctx context.Context, rideID, driverID uuid.UUID) (*EligibleOffer, error)
	ListEligible(ctx context.Context, driverID uuid.UUID, limit int) ([]EligibleOffer, error)
}
