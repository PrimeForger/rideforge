package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type RideRepository struct {
	db *sql.DB
}

func NewRideRepository(db *sql.DB) *RideRepository {
	return &RideRepository{db: db}
}

func (r *RideRepository) Save(ctx context.Context, rideEntity *ride.Ride) error {
	return saveRideVersioned(ctx, r.db, rideEntity)
}

var ErrOptimisticLockConflict = errors.New("optimistic lock conflict")

func (r *RideRepository) SaveTx(ctx context.Context, tx *sql.Tx, rideEntity *ride.Ride) error {
	return saveRideVersioned(ctx, tx, rideEntity)
}

type rideExecContext interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func saveRideVersioned(ctx context.Context, executor rideExecContext, rideEntity *ride.Ride) error {
	res, err := executor.ExecContext(ctx, rideUpdateVersionedTx,
		nullableRideDriverID(rideEntity.DriverID),
		rideEntity.PickupLatitude,
		rideEntity.PickupLongitude,
		string(rideEntity.Status),
		time.Now(),
		rideEntity.ID,
		rideEntity.Version,
	)

	if err != nil {
		return err
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}

	if rows == 0 {
		return ErrOptimisticLockConflict
	}

	// Update in-memory version after success
	rideEntity.Version++

	return nil
}

func (r *RideRepository) InsertTx(ctx context.Context, tx *sql.Tx, rideEntity *ride.Ride) error {
	_, err := tx.ExecContext(ctx, rideInsertTx,
		rideEntity.ID,
		rideEntity.RiderID,
		nullableRideDriverID(rideEntity.DriverID),
		rideEntity.PickupLatitude,
		rideEntity.PickupLongitude,
		string(rideEntity.Status),
		rideEntity.Version,
		rideEntity.CreatedAt,
		rideEntity.UpdatedAt,
	)
	return err
}

func (r *RideRepository) InsertWithGeographyTx(ctx context.Context, tx *sql.Tx, entity *ride.Ride, geo ports.RideGeography) error {
	_, err := tx.ExecContext(ctx, rideInsertWithGeographyTx, entity.ID, entity.RiderID, nullableRideDriverID(entity.DriverID),
		geo.PickupLat, geo.PickupLng, geo.DestinationLat, geo.DestinationLng,
		geo.Pickup.RegionID, geo.Destination.RegionID, geo.Pickup.AreaID,
		nullableUUID(geo.Destination.AreaID), string(entity.Status), entity.Version, entity.CreatedAt, entity.UpdatedAt)
	return err
}

func nullableRideDriverID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

func (r *RideRepository) GetByID(ctx context.Context, id uuid.UUID) (*ride.Ride, error) {

	query := rideGetByID

	row := r.db.QueryRowContext(ctx, query, id)

	var rideEntity ride.Ride
	var status string
	var driverID sql.NullString

	err := row.Scan(
		&rideEntity.ID,
		&rideEntity.RiderID,
		&driverID,
		&rideEntity.PickupLatitude,
		&rideEntity.PickupLongitude,
		&status,
		&rideEntity.Version,
		&rideEntity.CreatedAt,
		&rideEntity.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	if driverID.Valid {
		dID, _ := uuid.Parse(driverID.String)
		rideEntity.DriverID = dID
	}

	rideEntity.Status = ride.Status(status)

	return &rideEntity, nil
}

func (r *RideRepository) GetByIDTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) (*ride.Ride, error) {
	return getRideByIDTx(ctx, tx, id, rideGetByIDTx)
}

func (r *RideRepository) GetByIDForUpdateTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) (*ride.Ride, error) {
	entity, err := getRideByIDTx(ctx, tx, id, rideGetByIDForUpdateTx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ports.ErrRideNotFound
	}
	return entity, err
}

func getRideByIDTx(ctx context.Context, tx *sql.Tx, id uuid.UUID, query string) (*ride.Ride, error) {
	row := tx.QueryRowContext(ctx, query, id)

	var rideEntity ride.Ride
	var status string
	var driverID sql.NullString

	err := row.Scan(
		&rideEntity.ID,
		&rideEntity.RiderID,
		&driverID,
		&rideEntity.PickupLatitude,
		&rideEntity.PickupLongitude,
		&status,
		&rideEntity.Version,
		&rideEntity.CreatedAt,
		&rideEntity.UpdatedAt,
	)

	if err != nil {
		return nil, err
	}

	if driverID.Valid {
		dID, _ := uuid.Parse(driverID.String)
		rideEntity.DriverID = dID
	}

	rideEntity.Status = ride.Status(status)

	return &rideEntity, nil
}

func (r *RideRepository) GetActiveRides(ctx context.Context) ([]*ride.Ride, error) {
	query := rideGetActiveRides

	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var rides []*ride.Ride

	for rows.Next() {
		var rideEntity ride.Ride
		var status string
		var driverID sql.NullString

		err := rows.Scan(
			&rideEntity.ID,
			&rideEntity.RiderID,
			&driverID,
			&rideEntity.PickupLatitude,
			&rideEntity.PickupLongitude,
			&status,
			&rideEntity.Version,
			&rideEntity.CreatedAt,
			&rideEntity.UpdatedAt,
		)
		if err != nil {
			return nil, err
		}

		if driverID.Valid {
			dID, _ := uuid.Parse(driverID.String)
			rideEntity.DriverID = dID
		}

		rideEntity.Status = ride.Status(status)
		rides = append(rides, &rideEntity)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	return rides, nil
}

// ListActiveRidePage keeps recovery reads bounded without holding a snapshot
// transaction open while Redis is repaired.
func (r *RideRepository) ListActiveRidePage(ctx context.Context, after uuid.UUID, limit int) ([]*ride.Ride, error) {
	if limit < 1 || limit > 1000 {
		return nil, errors.New("invalid active ride recovery page size")
	}
	rows, err := r.db.QueryContext(ctx, rideListActivePage, after, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rides := make([]*ride.Ride, 0, limit)
	for rows.Next() {
		var entity ride.Ride
		var status string
		var driverID sql.NullString
		if err := rows.Scan(&entity.ID, &entity.RiderID, &driverID, &entity.PickupLatitude, &entity.PickupLongitude,
			&status, &entity.Version, &entity.CreatedAt, &entity.UpdatedAt); err != nil {
			return nil, err
		}
		if driverID.Valid {
			entity.DriverID, _ = uuid.Parse(driverID.String)
		}
		entity.Status = ride.Status(status)
		rides = append(rides, &entity)
	}
	return rides, rows.Err()
}
