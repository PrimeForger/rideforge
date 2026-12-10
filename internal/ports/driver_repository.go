package ports

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/driver"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/google/uuid"
)

var (
	ErrOfferUnavailable           = errors.New("driver offer is not pending")
	ErrDriverUnavailable          = errors.New("driver is not available")
	ErrMatchingAttemptUnavailable = errors.New("matching attempt unavailable")
	ErrMatchingBudgetExhausted    = errors.New("persisted matching budget exhausted")
	ErrRideNotMatchable           = errors.New("ride is not in matching state")
	ErrRideAlreadyAssigned        = errors.New("ride is already assigned to another driver")
)

type DriverRepository interface {
	HasActiveAssignmentTx(context.Context, *sql.Tx, uuid.UUID) (bool, error)
	MatchingPolicyTx(context.Context, *sql.Tx, uuid.UUID) (MatchingPolicy, error)
	FailMatchingTx(context.Context, *sql.Tx, uuid.UUID, int) error
	SaveOfferReservationTx(context.Context, *sql.Tx, uuid.UUID, uuid.UUID, uuid.UUID) error
	GetOfferReservationTx(context.Context, *sql.Tx, uuid.UUID, uuid.UUID) (uuid.UUID, error)
	MarkOfflineIfOnlineTx(ctx context.Context, tx *sql.Tx, driverID uuid.UUID) (bool, error)
	GetAvailableDrivers(ctx context.Context) ([]*driver.Driver, error)
	GetAvailableDriversExcludingTx(ctx context.Context, tx *sql.Tx, rideID uuid.UUID) ([]*driver.Driver, error)
	GetEligibleDriversTx(ctx context.Context, tx *sql.Tx, rideID uuid.UUID, driverIDs []uuid.UUID) ([]*driver.Driver, error)
	GetByID(ctx context.Context, id uuid.UUID) (*driver.Driver, error)
	GetByIDTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) (*driver.Driver, error)
	GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*driver.Driver, error)
	Save(ctx context.Context, d *driver.Driver) error
	SaveTx(ctx context.Context, tx *sql.Tx, d *driver.Driver) error
	InsertRideOfferTx(ctx context.Context, tx *sql.Tx, rideID, driverID uuid.UUID, attempt, generation int, offerTimeout time.Duration) error
	MarkDriverAcceptedTx(ctx context.Context, tx *sql.Tx, rideID, driverID uuid.UUID) error
	MarkDriverRejectedTx(ctx context.Context, tx *sql.Tx, rideID, driverID uuid.UUID) error
	CountRideAttemptsTx(ctx context.Context, tx *sql.Tx, rideID uuid.UUID) (int, error)
	ClaimMatchingAttemptTx(ctx context.Context, tx *sql.Tx, rideID uuid.UUID, expectedGeneration ...int) (int, error)
	UpdateOfferStatusTx(ctx context.Context, tx *sql.Tx, rideID, driverID uuid.UUID, status ride.OfferStatus) error
	GetActiveOfferDriversTx(ctx context.Context, tx *sql.Tx, rideID uuid.UUID, excludeDriverID uuid.UUID) ([]uuid.UUID, error)
	ExpireOtherOffersTx(ctx context.Context, tx *sql.Tx, rideID uuid.UUID, acceptedDriverID uuid.UUID) error
	MarkDriverBusyTx(ctx context.Context, tx *sql.Tx, driverID uuid.UUID) error
}

type MatchingPolicy struct {
	MaxAttempts int
	RetryDelay  time.Duration
	Expired     bool
}
