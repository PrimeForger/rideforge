package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type OfferDeliveryRepository struct{ db *sql.DB }

func NewOfferDeliveryRepository(db *sql.DB) *OfferDeliveryRepository {
	return &OfferDeliveryRepository{db: db}
}

func (r *OfferDeliveryRepository) ListEligiblePage(ctx context.Context, afterRideID, afterDriverID uuid.UUID, limit int) ([]ports.EligibleOffer, error) {
	if limit <= 0 || limit > 128 {
		return nil, errors.New("offer recovery page must be between 1 and 128")
	}
	rows, err := r.db.QueryContext(ctx, offerListEligiblePage, afterRideID, afterDriverID, limit)
	if err != nil {
		return nil, fmt.Errorf("list eligible offer recovery page: %w", err)
	}
	defer rows.Close()
	offers := make([]ports.EligibleOffer, 0, limit)
	for rows.Next() {
		var offer ports.EligibleOffer
		if err := rows.Scan(&offer.RideID, &offer.DriverID, &offer.Generation, &offer.ExpiresAt); err != nil {
			return nil, fmt.Errorf("scan eligible offer recovery page: %w", err)
		}
		offers = append(offers, offer)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate eligible offer recovery page: %w", err)
	}
	return offers, nil
}

func (r *OfferDeliveryRepository) GetEligible(ctx context.Context, rideID, driverID uuid.UUID) (*ports.EligibleOffer, error) {
	var offer ports.EligibleOffer
	err := r.db.QueryRowContext(ctx, offerGetEligible, rideID, driverID).Scan(
		&offer.RideID, &offer.DriverID, &offer.Generation, &offer.ExpiresAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get eligible driver offer: %w", err)
	}
	return &offer, nil
}

func (r *OfferDeliveryRepository) ListEligible(ctx context.Context, driverID uuid.UUID, limit int) ([]ports.EligibleOffer, error) {
	if limit <= 0 || limit > 32 {
		return nil, errors.New("offer reconnect limit must be between 1 and 32")
	}
	rows, err := r.db.QueryContext(ctx, offerListEligible, driverID, limit)
	if err != nil {
		return nil, fmt.Errorf("list eligible driver offers: %w", err)
	}
	defer rows.Close()
	offers := make([]ports.EligibleOffer, 0, limit)
	for rows.Next() {
		var offer ports.EligibleOffer
		if err := rows.Scan(&offer.RideID, &offer.DriverID, &offer.Generation, &offer.ExpiresAt); err != nil {
			return nil, fmt.Errorf("scan eligible driver offer: %w", err)
		}
		offers = append(offers, offer)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate eligible driver offers: %w", err)
	}
	return offers, nil
}
