package ports

import (
	"context"
	"database/sql"
	"errors"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/google/uuid"
)

var ErrRideNotFound = errors.New("ride not found")

type RideRepository interface {
	Save(ctx context.Context, r *ride.Ride) error
	InsertTx(ctx context.Context, tx *sql.Tx, rideEntity *ride.Ride) error
	InsertWithGeographyTx(ctx context.Context, tx *sql.Tx, rideEntity *ride.Ride, geography RideGeography) error
	SaveTx(ctx context.Context, tx *sql.Tx, rideEntity *ride.Ride) error
	GetByID(ctx context.Context, id uuid.UUID) (*ride.Ride, error)
	GetByIDTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) (*ride.Ride, error)
	GetByIDForUpdateTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) (*ride.Ride, error)
	GetActiveRides(ctx context.Context) ([]*ride.Ride, error)
}
