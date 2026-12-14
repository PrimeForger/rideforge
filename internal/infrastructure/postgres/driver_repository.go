package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/driver"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

type DriverRepository struct {
	db *sql.DB
}

func NewDriverRepository(db *sql.DB) *DriverRepository {
	return &DriverRepository{db: db}
}

// ListDriverStatusPage reads every business status so recovery can remove
// ineligible supply even when the Redis online set was lost.
func (r *DriverRepository) ListDriverStatusPage(ctx context.Context, after uuid.UUID, limit int) ([]*driver.Driver, error) {
	if limit < 1 || limit > 1000 {
		return nil, errors.New("invalid driver recovery page size")
	}
	rows, err := r.db.QueryContext(ctx, driverListStatusPage, after, limit)
	if err != nil {
		return nil, fmt.Errorf("list driver status page: %w", err)
	}
	defer rows.Close()
	result := make([]*driver.Driver, 0, limit)
	for rows.Next() {
		var d driver.Driver
		if err := rows.Scan(&d.ID, &d.Status, &d.StatusRevision); err != nil {
			return nil, err
		}
		result = append(result, &d)
	}
	return result, rows.Err()
}

func (d *DriverRepository) GetAvailableDrivers(ctx context.Context) ([]*driver.Driver, error) {

	query := driverGetAvailableDrivers

	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var drivers []*driver.Driver

	for rows.Next() {
		var dr driver.Driver
		var status string

		if err := rows.Scan(&dr.ID, &status, &dr.Lat, &dr.Lng, &dr.StatusRevision); err != nil {
			return nil, err
		}

		dr.Status = driver.Status(status)
		drivers = append(drivers, &dr)
	}

	return drivers, rows.Err()
}

func (r *DriverRepository) GetAvailableDriversExcludingTx(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
) ([]*driver.Driver, error) {

	query := driverGetAvailableDriversExcludingTx

	rows, err := tx.QueryContext(ctx, query, rideID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var drivers []*driver.Driver

	for rows.Next() {
		var d driver.Driver
		if err := rows.Scan(&d.ID, &d.Status); err != nil {
			return nil, err
		}
		drivers = append(drivers, &d)
	}

	return drivers, rows.Err()
}

func (r *DriverRepository) GetEligibleDriversTx(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
	driverIDs []uuid.UUID,
) ([]*driver.Driver, error) {

	if len(driverIDs) == 0 {
		return nil, nil
	}

	query := driverGetEligibleDriversTx

	rows, err := tx.QueryContext(ctx, query, pq.Array(driverIDs), rideID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var drivers []*driver.Driver

	for rows.Next() {
		var d driver.Driver

		err := rows.Scan(
			&d.ID,
			&d.Status,
			&d.AcceptanceRate,
			&d.CancellationRate,
			&d.TimeoutRate,
			&d.Rating,
			&d.CompletedRides,
			&d.LastAssignedAt,
			&d.Lat,
			&d.Lng,
		)
		if err != nil {
			return nil, err
		}

		drivers = append(drivers, &d)
	}

	return drivers, rows.Err()
}

func (d *DriverRepository) GetByID(ctx context.Context, id uuid.UUID) (*driver.Driver, error) {

	query := driverGetByID

	row := d.db.QueryRowContext(ctx, query, id)

	var dr driver.Driver
	var status string

	if err := row.Scan(&dr.ID, &status, &dr.StatusRevision); err != nil {
		return nil, err
	}

	dr.Status = driver.Status(status)

	return &dr, nil
}

func (d *DriverRepository) GetByIDTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) (*driver.Driver, error) {

	query := driverGetByIDForUpdateTx

	row := tx.QueryRowContext(ctx, query, id)

	var dr driver.Driver
	var status string

	if err := row.Scan(&dr.ID, &status, &dr.StatusRevision); err != nil {
		return nil, err
	}

	dr.Status = driver.Status(status)

	return &dr, nil
}

func (d *DriverRepository) GetByIDs(ctx context.Context, ids []uuid.UUID) ([]*driver.Driver, error) {

	query := driverGetByIDs

	rows, err := d.db.QueryContext(ctx, query, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var drivers []*driver.Driver

	for rows.Next() {
		var dr driver.Driver
		var status string

		if err := rows.Scan(&dr.ID, &status); err != nil {
			return nil, err
		}

		dr.Status = driver.Status(status)
		drivers = append(drivers, &dr)
	}

	return drivers, rows.Err()
}

func (d *DriverRepository) Save(ctx context.Context, dr *driver.Driver) error {

	query := driverSave

	_, err := d.db.ExecContext(ctx, query, dr.ID, string(dr.Status), dr.Lat, dr.Lng)
	return err
}

func (d *DriverRepository) SaveTx(ctx context.Context, tx *sql.Tx, dr *driver.Driver) error {

	query := driverSave

	if _, err := tx.ExecContext(ctx, query, dr.ID, string(dr.Status), dr.Lat, dr.Lng); err != nil {
		return err
	}
	return tx.QueryRowContext(ctx, driverGetStatusRevision, dr.ID).Scan(&dr.StatusRevision)
}

// MarkOfflineIfOnlineTx serializes with concurrent reservation and assignment
// updates at the driver row. A second recovery worker sees zero affected rows.
func (d *DriverRepository) MarkOfflineIfOnlineTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) (bool, error) {
	result, err := tx.ExecContext(ctx, driverMarkOfflineIfOnlineTx, id)
	if err != nil {
		return false, fmt.Errorf("mark online driver offline: %w", err)
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (r *DriverRepository) InsertRideOfferTx(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
	driverID uuid.UUID,
	attempt int,
	generation int,
	offerTimeout time.Duration,
) error {
	if offerTimeout <= 0 || offerTimeout.Milliseconds() <= 0 {
		return fmt.Errorf("offer timeout must be positive")
	}
	result, err := tx.ExecContext(ctx, driverInsertRideOfferTx, rideID, driverID, ride.OfferStatusOffered, attempt, generation, offerTimeout.Milliseconds())
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ports.ErrMatchingAttemptUnavailable
	}
	return nil
}

func (r *DriverRepository) MarkDriverAcceptedTx(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
	driverID uuid.UUID,
) error {
	if err := lockOperationalDriver(ctx, tx, driverID); err != nil {
		return err
	}

	result, err := tx.ExecContext(ctx, driverAcceptPendingOfferTx, rideID, driverID)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ports.ErrOfferUnavailable
	}
	return nil
}

func (r *DriverRepository) MarkDriverRejectedTx(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
	driverID uuid.UUID,
) error {

	_, err := tx.ExecContext(ctx, driverUpdatePendingOfferStatusTx, rideID, driverID, ride.OfferStatusRejected, ride.OfferStatusOffered)

	return err
}

func (r *DriverRepository) CountRideAttemptsTx(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
) (int, error) {

	var count int

	err := tx.QueryRowContext(ctx,
		driverCountRideAttemptsTx,
		rideID,
	).Scan(&count)

	return count, err
}

func (r *DriverRepository) SaveOfferReservationTx(ctx context.Context, tx *sql.Tx, rideID, driverID, owner uuid.UUID) error {
	res, err := tx.ExecContext(ctx, driverSaveOfferReservationTx, rideID, driverID, owner)
	if err != nil {
		return fmt.Errorf("save offer reservation owner: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("count saved offer reservation owners: %w", err)
	}
	if n != 1 {
		return ports.ErrOfferUnavailable
	}
	return nil
}
func (r *DriverRepository) GetOfferReservationTx(ctx context.Context, tx *sql.Tx, rideID, driverID uuid.UUID) (uuid.UUID, error) {
	var owner uuid.UUID
	err := tx.QueryRowContext(ctx, driverGetOfferReservationTx, rideID, driverID).Scan(&owner)
	if err != nil {
		return uuid.Nil, fmt.Errorf("load offer reservation owner: %w", err)
	}
	return owner, nil
}
func (r *DriverRepository) FailMatchingTx(ctx context.Context, tx *sql.Tx, rideID uuid.UUID, generation int) error {
	result, err := tx.ExecContext(ctx, rideFailMatchingTx, rideID, generation)
	if err != nil {
		return fmt.Errorf("fail matching: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ports.ErrMatchingAttemptUnavailable
	}
	return nil
}

func (r *DriverRepository) ClaimMatchingAttemptTx(ctx context.Context, tx *sql.Tx, rideID uuid.UUID, expectedGeneration ...int) (int, error) {
	var status string
	var currentGeneration int
	var maximum int
	var expired bool
	if err := tx.QueryRowContext(ctx, rideLockMatchingAttemptTx, rideID).Scan(&status, &currentGeneration, &maximum, &expired); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ports.ErrMatchingAttemptUnavailable
		}
		return 0, err
	}
	if status != string(ride.StatusMatching) {
		return 0, ports.ErrMatchingAttemptUnavailable
	}
	if len(expectedGeneration) != 0 && currentGeneration != expectedGeneration[0] {
		return 0, ports.ErrMatchingAttemptUnavailable
	}
	var hasPendingOffers bool
	if err := tx.QueryRowContext(ctx, rideHasPendingOffersTx, rideID).Scan(&hasPendingOffers); err != nil {
		return 0, err
	}
	if hasPendingOffers {
		return 0, ports.ErrMatchingAttemptUnavailable
	}
	if expired || currentGeneration >= maximum {
		return currentGeneration, ports.ErrMatchingBudgetExhausted
	}
	var generation int
	err := tx.QueryRowContext(ctx, rideIncrementMatchingAttemptTx, rideID).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ports.ErrMatchingAttemptUnavailable
	}
	if err != nil {
		return 0, err
	}
	return generation, nil
}

func (r *DriverRepository) MatchingPolicyTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) (ports.MatchingPolicy, error) {
	var p ports.MatchingPolicy
	var ms int64
	err := tx.QueryRowContext(ctx, rideMatchingPolicyTx, id).Scan(&p.MaxAttempts, &ms, &p.Expired)
	p.RetryDelay = time.Duration(ms) * time.Millisecond
	if err != nil {
		return p, fmt.Errorf("read persisted matching policy: %w", err)
	}
	return p, nil
}

func (r *DriverRepository) UpdateOfferStatusTx(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
	driverID uuid.UUID,
	status ride.OfferStatus,
) error {

	_, err := tx.ExecContext(ctx, driverUpdateOfferStatusTx, rideID, driverID, string(status))

	return err
}

func (r *DriverRepository) GetActiveOfferDriversTx(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
	excludeDriverID uuid.UUID,
) ([]uuid.UUID, error) {

	rows, err := tx.QueryContext(ctx, driverGetActiveOfferDriversTx, rideID, excludeDriverID)

	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []uuid.UUID

	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}

	return ids, rows.Err()
}

func (r *DriverRepository) ExpireOtherOffersTx(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
	acceptedDriverID uuid.UUID,
) error {

	_, err := tx.ExecContext(ctx, driverExpireOtherOffersTx, rideID, acceptedDriverID)

	return err
}

func (r *DriverRepository) MarkDriverBusyTx(
	ctx context.Context,
	tx *sql.Tx,
	driverID uuid.UUID,
) error {

	result, err := tx.ExecContext(ctx, driverMarkDriverBusyTx, driverID)
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return ports.ErrDriverUnavailable
	}
	return nil
}

func (d *DriverRepository) HasActiveAssignmentTx(ctx context.Context, tx *sql.Tx, id uuid.UUID) (bool, error) {
	var active bool
	err := tx.QueryRowContext(ctx, driverHasActiveAssignmentTx, id).Scan(&active)
	return active, err
}
