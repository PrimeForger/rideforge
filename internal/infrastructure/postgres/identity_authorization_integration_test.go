package postgres_test

import (
	"context"
	"errors"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"testing"
	"time"
)

func TestSuspensionFencesNewOffersAndDelayedAcceptance(t *testing.T) {
	db, _, drivers := dispatchTestDB(t)
	driverID, rideID := uuid.New(), uuid.New()
	insertDispatchDriver(t, db, driverID, "ONLINE")
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusOffered, 1)
	if _, err := db.Exec(`UPDATE drivers SET approval_status='SUSPENDED' WHERE id=$1`, driverID); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := drivers.MarkDriverAcceptedTx(context.Background(), tx, rideID, driverID); !errors.Is(err, ports.ErrDriverUnauthorized) {
		t.Fatal("delayed acceptance bypassed suspension", err)
	}
	anotherRide := uuid.New()
	insertDispatchRide(t, db, anotherRide, ride.StatusMatching, nil)
	if _, err := db.Exec(`INSERT INTO ride_driver_offers(ride_id,driver_id,status,attempt,expires_at) VALUES($1,$2,'OFFERED',1,$3)`, anotherRide, driverID, time.Now().Add(time.Minute)); err == nil {
		t.Fatal("database final guard allowed new suspended offer")
	}
	eligible, err := drivers.GetEligibleDriversTx(context.Background(), tx, anotherRide, []uuid.UUID{driverID})
	if err != nil || len(eligible) != 0 {
		t.Fatal("suspended matching supply", eligible, err)
	}
}
