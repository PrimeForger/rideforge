package ports

import (
	"context"
	"database/sql"
	"errors"

	"github.com/google/uuid"
)

var (
	ErrGeographyUnresolved = errors.New("administrative region is not configured for coordinate")
	ErrGeographyAmbiguous  = errors.New("multiple geographic boundaries cover coordinate")
	ErrAreaUnsupported     = errors.New("pickup or destination is not supported by service-area policy")
	ErrDriverUnauthorized  = errors.New("driver is not authorized for ride region")
)

type ResolvedLocation struct {
	RegionID uuid.UUID
	AreaID   uuid.UUID // Nil when no configured service-area boundary covers the point.
}

type RideGeography struct {
	Pickup                         ResolvedLocation
	Destination                    ResolvedLocation
	PickupLat, PickupLng           float64
	DestinationLat, DestinationLng float64
}

// GeographicResolver only resolves configured boundaries. It makes no service
// or driver-authorization decision.
type GeographicResolver interface {
	ResolveTx(context.Context, *sql.Tx, float64, float64) (ResolvedLocation, error)
	GetRideGeographyTx(context.Context, *sql.Tx, uuid.UUID) (RideGeography, error)
}

type ServiceAreaPolicy interface {
	ValidateRouteTx(context.Context, *sql.Tx, RideGeography) error
}

type DriverOperatingAuthorization interface {
	EligibleDrivers(context.Context, RideGeography, []uuid.UUID) (map[uuid.UUID]struct{}, error)
	CheckDriverTx(context.Context, *sql.Tx, RideGeography, uuid.UUID) error
}
