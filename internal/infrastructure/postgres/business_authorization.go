package postgres

import (
	"context"
	"database/sql"
	"errors"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

func (r *IdentityRepository) AuthorizeTx(ctx context.Context, tx *sql.Tx, p ports.Principal, driver, operational bool) error {
	var status string
	// Driver -> account lock order matches assignment and approval transitions.
	if driver {
		var approval string
		err := tx.QueryRowContext(ctx, `SELECT approval_status FROM drivers WHERE id=$1 AND account_id=$2 FOR SHARE`, p.DriverID, p.AccountID).Scan(&approval)
		if errors.Is(err, sql.ErrNoRows) {
			return ports.ErrForbidden
		}
		if err != nil {
			return ports.ErrIdentityUnavailable
		}
		if operational && approval != "APPROVED" {
			return ports.ErrForbidden
		}
	}
	err := tx.QueryRowContext(ctx, `SELECT status FROM accounts WHERE id=$1 FOR SHARE`, p.AccountID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.ErrForbidden
	}
	if err != nil {
		return ports.ErrIdentityUnavailable
	}
	if status != "ACTIVE" {
		return ports.ErrForbidden
	}
	if !driver {
		var owns bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM riders WHERE id=$1 AND account_id=$2)`, p.RiderID, p.AccountID).Scan(&owns); err != nil {
			return ports.ErrIdentityUnavailable
		}
		if !owns {
			return ports.ErrForbidden
		}
	}
	return nil
}
func (r *IdentityRepository) AuthorizeOfferTx(ctx context.Context, tx *sql.Tx, rideID, driverID uuid.UUID) error {
	var allowed bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM ride_driver_offers o JOIN rides r ON r.id=o.ride_id
 WHERE o.ride_id=$1 AND o.driver_id=$2 AND o.status='OFFERED' AND o.expires_at>clock_timestamp()
 AND r.status='MATCHING' AND r.dispatch_attempt=o.attempt AND r.matching_deadline_at>clock_timestamp())`, rideID, driverID).Scan(&allowed)
	if err != nil {
		return ports.ErrIdentityUnavailable
	}
	if !allowed {
		return ports.ErrForbidden
	}
	return nil
}

// lockOperationalDriver serializes final worker authorization with approval and suspension.
func lockOperationalDriver(ctx context.Context, tx *sql.Tx, driverID uuid.UUID) error {
	var allowed bool
	err := tx.QueryRowContext(ctx, `SELECT d.approval_status='APPROVED' AND a.status='ACTIVE'
 FROM drivers d JOIN accounts a ON a.id=d.account_id WHERE d.id=$1 FOR SHARE OF d,a`, driverID).Scan(&allowed)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.ErrDriverUnauthorized
	}
	if err != nil {
		return err
	}
	if !allowed {
		return ports.ErrDriverUnauthorized
	}
	return nil
}
