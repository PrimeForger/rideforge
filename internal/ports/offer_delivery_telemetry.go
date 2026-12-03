package ports

import (
	"context"

	"github.com/google/uuid"
)

// OfferDeliveryTelemetry records transport observations only. It never decides
// whether an offer may be accepted, displayed, or expired.
type OfferDeliveryTelemetry interface {
	RecordRoutingAttempt(ctx context.Context, rideID, driverID uuid.UUID, generation int) error
	RecordWebSocketWrite(ctx context.Context, rideID, driverID uuid.UUID, generation int) error
	RecordPushAccepted(ctx context.Context, rideID, driverID uuid.UUID, generation int) error
	RecordFailure(ctx context.Context, rideID, driverID uuid.UUID, generation int, reason string) error
	RecordClientAck(ctx context.Context, rideID, driverID uuid.UUID, generation int) (bool, error)
}
