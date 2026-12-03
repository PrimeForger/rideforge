package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type OfferExpirationRepository struct{ db *sql.DB }

func NewOfferExpirationRepository(db *sql.DB) *OfferExpirationRepository {
	return &OfferExpirationRepository{db: db}
}

func (r *OfferExpirationRepository) FindDue(ctx context.Context, limit int) ([]ports.DueOffer, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("due offer limit must be positive")
	}
	rows, err := r.db.QueryContext(ctx, offerFindDue, limit)
	if err != nil {
		return nil, fmt.Errorf("find due offers: %w", err)
	}
	defer rows.Close()
	offers := make([]ports.DueOffer, 0, limit)
	for rows.Next() {
		var offer ports.DueOffer
		if err := rows.Scan(&offer.RideID, &offer.DriverID); err != nil {
			return nil, fmt.Errorf("scan due offer: %w", err)
		}
		offers = append(offers, offer)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate due offers: %w", err)
	}
	return offers, nil
}

func (r *OfferExpirationRepository) CountDue(ctx context.Context) (int64, error) {
	var count int64
	if err := r.db.QueryRowContext(ctx, offerCountDue).Scan(&count); err != nil {
		return 0, fmt.Errorf("count due offers: %w", err)
	}
	return count, nil
}

func (r *OfferExpirationRepository) ExpireDueTx(ctx context.Context, tx *sql.Tx, rideID, driverID uuid.UUID) (ports.OfferExpirationResult, error) {
	var result ports.OfferExpirationResult
	var rideStatus string
	var currentGeneration int
	err := tx.QueryRowContext(ctx, offerLockRide, rideID).Scan(&rideStatus, &currentGeneration)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return result, fmt.Errorf("lock offer ride: %w", err)
	}

	err = tx.QueryRowContext(ctx, offerExpireDue, rideID, driverID).Scan(&result.Generation, &result.Deadline)
	if errors.Is(err, sql.ErrNoRows) {
		return result, nil
	}
	if err != nil {
		return result, fmt.Errorf("expire due offer: %w", err)
	}
	result.Expired = true
	result.Deadline = result.Deadline.UTC()

	var pending bool
	if err := tx.QueryRowContext(ctx, offerHasPendingRideOffers, rideID).Scan(&pending); err != nil {
		return ports.OfferExpirationResult{}, fmt.Errorf("check remaining offers: %w", err)
	}
	result.EmitRetry = rideStatus == "MATCHING" && currentGeneration == result.Generation && !pending
	return result, nil
}
