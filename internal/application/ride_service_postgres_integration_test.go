package application

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/google/uuid"
)

func TestRideCreationRequestedEventAndMatchingTransitionAgainstPostgres(t *testing.T) {
	url := os.Getenv("RIDEFORGE_TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_POSTGRES_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_DATABASE_URL is required for PostgreSQL integration tests")
		}
		t.Skip("RIDEFORGE_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := postgres.NewDB(ctx, url)
	if err != nil {
		t.Fatalf("connect to migrated PostgreSQL test database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	rideRepo := postgres.NewRideRepository(db)
	txManager := postgres.NewTxManager(db)
	geography := postgres.NewPostGISResolver(db)
	service := NewRideService(rideRepo, txManager, postgres.NewOutboxRepository(db), geography, postgres.NewServiceAreaPolicyRepository(geography), postgres.NewDriverRepository(db))
	latitude, longitude := 12.5, 75.1
	setupSyntheticRideArea(t, db, latitude, longitude)
	rideID, err := service.CreateRide(ctx, CreateRideRequest{
		RiderID: uuid.New(), PickupLatitude: &latitude, PickupLongitude: &longitude,
		DestinationLatitude: &latitude, DestinationLongitude: &longitude,
	})
	if err != nil {
		t.Fatalf("create ride: %v", err)
	}
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM outbox_events WHERE aggregate_id = $1`, rideID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM rides WHERE id = $1`, rideID)
	})

	var requestedCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox_events WHERE aggregate_id = $1 AND event_type = 'ride.requested'`, rideID).Scan(&requestedCount); err != nil {
		t.Fatal(err)
	}
	if requestedCount != 1 {
		t.Fatalf("ride.requested outbox rows = %d, want 1", requestedCount)
	}
	if err := txManager.WithinTx(ctx, func(tx *sql.Tx) error {
		return service.StartMatchingTx(ctx, tx, rideID)
	}); err != nil {
		t.Fatalf("transition requested ride to matching: %v", err)
	}
	loaded, err := rideRepo.GetByID(ctx, rideID)
	if err != nil {
		t.Fatalf("load matching ride: %v", err)
	}
	if loaded.Status != ride.StatusMatching {
		t.Fatalf("ride status = %s, want %s", loaded.Status, ride.StatusMatching)
	}
	if loaded.Version != 1 {
		t.Fatalf("loaded ride version = %d, want 1 after matching transition", loaded.Version)
	}
	var matchingStartedCount int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM outbox_events WHERE aggregate_id = $1 AND event_type = 'matching.started'`, rideID).Scan(&matchingStartedCount); err != nil {
		t.Fatal(err)
	}
	if matchingStartedCount != 1 {
		t.Fatalf("matching.started outbox rows = %d, want 1", matchingStartedCount)
	}
}
