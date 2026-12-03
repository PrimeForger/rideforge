package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

func TestAcceptanceRechecksRevokedGrantAndChangedAreaRoute(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	service := newDispatchResponseService(db, rides, drivers)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	insertDispatchDriver(t, db, driverID, "ONLINE")
	insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusOffered, 1)
	geoAny, ok := dispatchGeography.Load(db)
	if !ok {
		t.Fatal("synthetic geography missing")
	}
	geo := geoAny.(dispatchTestGeography)
	ctx := context.Background()

	if _, err := db.ExecContext(ctx, `UPDATE driver_region_authorizations SET active=false WHERE driver_id=$1 AND administrative_region_id=$2`, driverID, geo.region); err != nil {
		t.Fatal(err)
	}
	assertRejected := func(want error) {
		t.Helper()
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := service.HandleDriverAccepted(ctx, tx, rideID, driverID); !errors.Is(err, want) {
			_ = tx.Rollback()
			t.Fatalf("acceptance error=%v, want %v", err, want)
		}
		if err := tx.Rollback(); err != nil {
			t.Fatal(err)
		}
		assertNoAcceptanceEffects(t, db, rideID, driverID, "MATCHING", "ONLINE")
		var status string
		if err := db.QueryRowContext(ctx, `SELECT status FROM ride_driver_offers WHERE ride_id=$1 AND driver_id=$2`, rideID, driverID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != string(ride.OfferStatusOffered) {
			t.Fatalf("offer status after rollback=%s", status)
		}
	}
	assertRejected(ports.ErrDriverUnauthorized)
	if _, err := db.ExecContext(ctx, `UPDATE driver_region_authorizations SET active=true WHERE driver_id=$1 AND administrative_region_id=$2`, driverID, geo.region); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE service_area_routes SET active=false WHERE id=$1`, geo.route); err != nil {
		t.Fatal(err)
	}
	assertRejected(ports.ErrAreaUnsupported)
	if _, err := db.ExecContext(ctx, `UPDATE service_area_routes SET active=true WHERE id=$1`, geo.route); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.HandleDriverAccepted(ctx, tx, rideID, driverID); err != nil {
		_ = tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var assigned sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT driver_id FROM rides WHERE id=$1 AND status='ACCEPTED'`, rideID).Scan(&assigned); err != nil {
		t.Fatal(err)
	}
	if !assigned.Valid || assigned.String != driverID.String() {
		t.Fatalf("assignment=%+v", assigned)
	}
}

func TestDriverGrantRevocationWaitsForAcceptedRideCommit(t *testing.T) {
	db, rides, drivers := dispatchTestDB(t)
	service := newDispatchResponseService(db, rides, drivers)
	rideID, driverID := uuid.New(), uuid.New()
	insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
	insertDispatchDriver(t, db, driverID, "ONLINE")
	insertDispatchOffer(t, db, rideID, driverID, ride.OfferStatusOffered, 1)
	geoAny, _ := dispatchGeography.Load(db)
	geo := geoAny.(dispatchTestGeography)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	acceptTx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer acceptTx.Rollback()
	if err := service.HandleDriverAccepted(ctx, acceptTx, rideID, driverID); err != nil {
		t.Fatal(err)
	}

	pidCh := make(chan int, 1)
	resultCh := make(chan error, 1)
	go func() {
		conn, err := db.Conn(ctx)
		if err != nil {
			resultCh <- err
			return
		}
		defer conn.Close()
		var pid int
		if err := conn.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
			resultCh <- err
			return
		}
		pidCh <- pid
		_, err = conn.ExecContext(ctx, `UPDATE driver_region_authorizations SET active=false WHERE driver_id=$1 AND administrative_region_id=$2`, driverID, geo.region)
		resultCh <- err
	}()
	waitForBlockedBackend(t, db, receiveBackendPID(t, pidCh, resultCh), resultCh)
	if err := acceptTx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-resultCh; err != nil {
		t.Fatal(err)
	}
	var status string
	var active bool
	if err := db.QueryRowContext(ctx, `SELECT status FROM rides WHERE id=$1`, rideID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT active FROM driver_region_authorizations WHERE driver_id=$1 AND administrative_region_id=$2`, driverID, geo.region).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if status != "ACCEPTED" || active {
		t.Fatalf("commit/revocation order: ride=%s grant_active=%t", status, active)
	}
}
