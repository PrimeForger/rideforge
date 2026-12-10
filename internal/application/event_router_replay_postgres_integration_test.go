package application

import (
	"context"
	"os"
	"testing"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

func TestEventRouterReplayDoesNotDuplicateAuthoritativeWrites(t *testing.T) {
	url := os.Getenv("RIDEFORGE_TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_POSTGRES_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_DATABASE_URL is required")
		}
		t.Skip("RIDEFORGE_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := postgres.NewDB(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rides := postgres.NewRideRepository(db)
	txManager := postgres.NewTxManager(db)
	geography := postgres.NewPostGISResolver(db)
	service := NewRideService(rides, txManager, postgres.NewOutboxRepository(db), geography, postgres.NewServiceAreaPolicyRepository(geography), postgres.NewDriverRepository(db))
	lat, lng := 12.5, 75.1
	setupSyntheticRideArea(t, db, lat, lng)
	rideID, err := service.CreateRide(ctx, CreateRideRequest{
		RiderID: uuid.New(), PickupLatitude: &lat, PickupLongitude: &lng,
		DestinationLatitude: &lat, DestinationLongitude: &lng,
	})
	if err != nil {
		t.Fatal(err)
	}
	eventID := uuid.New()
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.ExecContext(cleanupCtx, "DELETE FROM processed_events WHERE event_id = $1", eventID)
		_, _ = db.ExecContext(cleanupCtx, "DELETE FROM outbox_events WHERE aggregate_id = $1", rideID)
		_, _ = db.ExecContext(cleanupCtx, "DELETE FROM rides WHERE id = $1", rideID)
	})
	router := &EventRouter{
		txManager: txManager, processedEventRepo: postgres.NewProcessedEventRepository(db),
		rideService: service, logger: zap.NewNop(),
	}
	envelope := appevents.Envelope{ID: eventID.String(), Type: "ride.requested", Data: map[string]any{"ride_id": rideID.String()}}
	if err := router.handleTransactional(ctx, envelope); err != nil {
		t.Fatal(err)
	}
	// A process exit or failed Kafka commit after this point must replay safely.
	if err := router.handleTransactional(ctx, envelope); err != nil {
		t.Fatal(err)
	}
	loaded, err := rides.GetByID(ctx, rideID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Status != ride.StatusMatching || loaded.Version != 1 {
		t.Fatalf("ride status/version = %s/%d, want MATCHING/1", loaded.Status, loaded.Version)
	}
	var outboxCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM outbox_events WHERE aggregate_id = $1 AND event_type = 'matching.started'", rideID).Scan(&outboxCount); err != nil {
		t.Fatal(err)
	}
	if outboxCount != 1 {
		t.Fatalf("matching.started outbox records = %d, want 1", outboxCount)
	}
}

func TestFailedSideEffectLeavesNoProcessedMarker(t *testing.T) {
	url := os.Getenv("RIDEFORGE_TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_POSTGRES_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_DATABASE_URL is required")
		}
		t.Skip("RIDEFORGE_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	db, err := postgres.NewDB(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	eventID := uuid.New()
	t.Cleanup(func() {
		cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cleanupCancel()
		_, _ = db.ExecContext(cleanupCtx, "DELETE FROM processed_events WHERE event_id = $1", eventID)
	})
	processedEvents := postgres.NewProcessedEventRepository(db)
	router := &EventRouter{processedEventRepo: processedEvents, logger: zap.NewNop()}
	envelope := appevents.Envelope{ID: eventID.String(), Type: "driver.offered", Data: map[string]any{"ride_id": "invalid"}}
	if err := router.handleSideEffect(ctx, envelope); !appevents.IsPermanent(err) {
		t.Fatalf("handler error=%v, want permanent payload error", err)
	}
	processed, err := processedEvents.IsProcessed(ctx, eventID, "matching-service")
	if err != nil {
		t.Fatal(err)
	}
	if processed {
		t.Fatal("failed side effect left a processed-event marker")
	}
}
