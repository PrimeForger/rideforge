package application

import (
	"errors"
	"math"

	"github.com/google/uuid"
)

type CreateRideRequest struct {
	RiderID              uuid.UUID
	PickupLatitude       *float64
	PickupLongitude      *float64
	DestinationLatitude  *float64
	DestinationLongitude *float64
}

func (r CreateRideRequest) ValidateCoordinates() error {
	for _, point := range []struct {
		name     string
		lat, lng *float64
	}{{"pickup", r.PickupLatitude, r.PickupLongitude}, {"destination", r.DestinationLatitude, r.DestinationLongitude}} {
		if point.lat == nil || point.lng == nil {
			return errors.New(point.name + " latitude and longitude are required")
		}
		if math.IsNaN(*point.lat) || math.IsInf(*point.lat, 0) || *point.lat < -90 || *point.lat > 90 {
			return errors.New(point.name + " latitude must be between -90 and 90")
		}
		if math.IsNaN(*point.lng) || math.IsInf(*point.lng, 0) || *point.lng < -180 || *point.lng > 180 {
			return errors.New(point.name + " longitude must be between -180 and 180")
		}
	}
	return nil
}
