package realtime

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

type UnavailablePushNotifier struct{}

var ErrPushUnavailable = errors.New("push provider is not configured")

func NewUnavailablePushNotifier() *UnavailablePushNotifier {
	return &UnavailablePushNotifier{}
}

func (n *UnavailablePushNotifier) SendRideOffer(
	ctx context.Context,
	rideID uuid.UUID,
	driverID uuid.UUID,
) error {
	return ErrPushUnavailable
}
