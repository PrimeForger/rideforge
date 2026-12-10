package postgres_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/google/uuid"
)

func TestUnassignedRideRepositoryPersistsNullDriverAndAllowsOfferDelivery(t *testing.T) {
	db, rides, _ := dispatchTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rideEntity := ride.NewRide(uuid.New(), 17.385, 78.4867)
	if err := rideEntity.StartMatching(); err != nil {
		t.Fatal(err)
	}
	driverID := uuid.New()
	insertDispatchDriver(t, db, driverID, "ONLINE")
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM ride_driver_offers WHERE ride_id = $1`, rideEntity.ID)
		_, _ = db.Exec(`DELETE FROM rides WHERE id = $1`, rideEntity.ID)
	})
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := rides.InsertTx(ctx, tx, rideEntity); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var assigned sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT driver_id FROM rides WHERE id = $1`, rideEntity.ID).Scan(&assigned); err != nil {
		t.Fatal(err)
	}
	if assigned.Valid {
		t.Fatalf("new ride has assigned driver %q", assigned.String)
	}
	if _, err := db.ExecContext(ctx, `UPDATE rides SET dispatch_attempt = 1 WHERE id = $1`, rideEntity.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ride_driver_offers (ride_id, driver_id, status, attempt, expires_at) VALUES ($1, $2, 'OFFERED', 1, clock_timestamp() + interval '1 minute')`, rideEntity.ID, driverID); err != nil {
		t.Fatal(err)
	}
	if offer, err := postgres.NewOfferDeliveryRepository(db).GetEligible(ctx, rideEntity.ID, driverID); err != nil || offer == nil {
		t.Fatalf("new ride offer ineligible: offer=%+v err=%v", offer, err)
	}
}

func TestOfferDeliveryReaderUsesAuthoritativeEligibility(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	driverID := uuid.New()
	insertDispatchDriver(t, db, driverID, "ONLINE")
	rideID := uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	if _, err := db.ExecContext(ctx, `UPDATE rides SET dispatch_attempt = 2 WHERE id = $1`, rideID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ride_driver_offers (ride_id, driver_id, status, attempt, expires_at) VALUES ($1, $2, 'OFFERED', 2, clock_timestamp() + interval '1 minute')`, rideID, driverID); err != nil {
		t.Fatal(err)
	}
	reader := postgres.NewOfferDeliveryRepository(db)
	offer, err := reader.GetEligible(ctx, rideID, driverID)
	if err != nil || offer == nil || offer.Generation != 2 || !offer.ExpiresAt.After(time.Now()) {
		t.Fatalf("eligible offer = %+v, %v", offer, err)
	}
	list, err := reader.ListEligible(ctx, driverID, 1)
	if err != nil || len(list) != 1 || list[0].RideID != rideID {
		t.Fatalf("reconnect offers = %+v, %v", list, err)
	}
	for _, mutation := range []struct {
		name string
		sql  string
		args []any
	}{
		{"expired", `UPDATE ride_driver_offers SET expires_at = clock_timestamp() - interval '1 second' WHERE ride_id = $1`, []any{rideID}},
		{"accepted", `UPDATE ride_driver_offers SET status = 'ACCEPTED' WHERE ride_id = $1`, []any{rideID}},
		{"superseded", `UPDATE rides SET dispatch_attempt = 3 WHERE id = $1`, []any{rideID}},
		{"assigned", `UPDATE rides SET status = 'ACCEPTED', driver_id = $2 WHERE id = $1`, []any{rideID, driverID}},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			if _, err := db.ExecContext(ctx, `UPDATE ride_driver_offers SET status = 'OFFERED', expires_at = clock_timestamp() + interval '1 minute' WHERE ride_id = $1`, rideID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, `UPDATE rides SET status = 'MATCHING', driver_id = NULL, dispatch_attempt = 2 WHERE id = $1`, rideID); err != nil {
				t.Fatal(err)
			}
			if _, err := db.ExecContext(ctx, mutation.sql, mutation.args...); err != nil {
				t.Fatal(err)
			}
			if offer, err := reader.GetEligible(ctx, rideID, driverID); err != nil || offer != nil {
				t.Fatalf("ineligible lookup = %+v, %v", offer, err)
			}
			if offers, err := reader.ListEligible(ctx, driverID, 10); err != nil || len(offers) != 0 {
				t.Fatalf("ineligible reconnect = %+v, %v", offers, err)
			}
			page, err := reader.ListEligiblePage(ctx, uuid.Nil, uuid.Nil, 128)
			if err != nil {
				t.Fatal(err)
			}
			for _, offer := range page {
				if offer.RideID == rideID {
					t.Fatal("ineligible connected recovery offer")
				}
			}
		})
	}
}

func TestConnectedOfferPageDoesNotSkipDriversOfSameRide(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rideID := uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	if _, err := db.ExecContext(ctx, `UPDATE rides SET dispatch_attempt=1 WHERE id=$1`, rideID); err != nil {
		t.Fatal(err)
	}
	wanted := make(map[uuid.UUID]bool)
	for range 3 {
		id := uuid.New()
		insertDispatchDriver(t, db, id, "ONLINE")
		wanted[id] = true
		if _, err := db.ExecContext(ctx, `INSERT INTO ride_driver_offers(ride_id,driver_id,status,attempt,expires_at) VALUES($1,$2,'OFFERED',1,clock_timestamp()+interval '1 minute')`, rideID, id); err != nil {
			t.Fatal(err)
		}
	}
	reader := postgres.NewOfferDeliveryRepository(db)
	seen := make(map[uuid.UUID]bool)
	afterRide, afterDriver := uuid.Nil, uuid.Nil
	for pages := 0; pages < 1000; pages++ {
		page, err := reader.ListEligiblePage(ctx, afterRide, afterDriver, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		offer := page[0]
		if offer.RideID == rideID {
			if !wanted[offer.DriverID] || seen[offer.DriverID] {
				t.Fatal("duplicate or foreign page member")
			}
			seen[offer.DriverID] = true
		}
		afterRide, afterDriver = offer.RideID, offer.DriverID
	}
	if len(seen) != 3 {
		t.Fatalf("paged recovery saw %d of 3 drivers", len(seen))
	}
	for _, limit := range []int{0, -1, 129} {
		if _, err := reader.ListEligiblePage(ctx, uuid.Nil, uuid.Nil, limit); err == nil {
			t.Fatal("unbounded page accepted")
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE rides SET matching_deadline_at=clock_timestamp()-interval '1 second' WHERE id=$1`, rideID); err != nil {
		t.Fatal(err)
	}
	page, err := reader.ListEligiblePage(ctx, uuid.Nil, uuid.Nil, 128)
	if err != nil {
		t.Fatal(err)
	}
	for _, offer := range page {
		if offer.RideID == rideID {
			t.Fatal("overall-deadline-expired ride recovered")
		}
	}
}
