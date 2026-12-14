package realtime_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/testsupport/identityfixture"
	"github.com/google/uuid"
)

// The socket is established before the authoritative offer exists. No route
// instruction is published, so reconnect recovery cannot satisfy this test.
func TestConnectedOfferRecoversWithoutRouteOrReconnect(t *testing.T) {
	if os.Getenv("RIDEFORGE_TEST_DATABASE_URL") == "" || os.Getenv("RIDEFORGE_TEST_REDIS_ADDR") == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_POSTGRES_TESTS") == "1" || os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("PostgreSQL and Redis are required")
		}
		t.Skip("PostgreSQL and Redis are not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	db, err := postgres.NewDB(ctx, os.Getenv("RIDEFORGE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	driverID, rideID := uuid.New(), uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO drivers(id,status) VALUES($1,'ONLINE')`, driverID); err != nil {
		t.Fatal(err)
	}
	identityfixture.ApproveDriver(t, db, driverID)
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		_, _ = db.ExecContext(cleanup, `DELETE FROM ride_driver_offers WHERE ride_id=$1`, rideID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM rides WHERE id=$1`, rideID)
		_, _ = db.ExecContext(cleanup, `DELETE FROM drivers WHERE id=$1`, driverID)
	})
	api := startProcessAPI(t)
	conn := connectDriver(t, api, driverID)
	if _, err := db.ExecContext(ctx, `INSERT INTO rides(id,rider_id,pickup_latitude,pickup_longitude,status,dispatch_attempt,created_at,updated_at) VALUES($1,$2,10,20,'MATCHING',1,now(),now())`, rideID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ride_driver_offers(ride_id,driver_id,status,attempt,expires_at) VALUES($1,$2,'OFFERED',1,clock_timestamp()+interval '10 seconds')`, rideID, driverID); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var message struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	if err := conn.ReadJSON(&message); err != nil {
		eligible, lookupErr := postgres.NewOfferDeliveryRepository(db).GetEligible(ctx, rideID, driverID)
		t.Fatalf("connected offer not recovered within 5s: %v; still eligible=%t, lookup=%v", err, eligible != nil, lookupErr)
	}
	if message.Type != "ride.offer.received" || message.Data["ride_id"] != rideID.String() {
		t.Fatalf("unexpected recovered message: %+v", message)
	}
	t.Logf("connected pending offer recovered without route or reconnect in %s", time.Since(started))
}
