//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	goredis "github.com/redis/go-redis/v9"
)

type stage85cMovementFixture struct {
	api1, api2, secret                     string
	driver, otherDriver, destinationRegion uuid.UUID
	lat, lng                               float64
}

// Configuration grants remain independent of physical movement. The caller has
// already completed both synthetic-market rides using actual application APIs.
func verifyStage85cMovement(t *testing.T, ctx context.Context, db *sql.DB, rdb *goredis.Client, f stage85cMovementFixture) {
	t.Helper()
	if status, _ := stage84PostJSON(ctx, f.api2+"/driver/offline", map[string]any{"driver_id": f.otherDriver}, ""); status != 202 {
		t.Fatal("movement fixture offline failed")
	}
	if err := stage84Eventually(ctx, func() (bool, error) {
		a, err := rdb.HGet(ctx, "driver:"+f.driver.String(), "status").Result()
		b, err2 := rdb.HGet(ctx, "driver:"+f.otherDriver.String(), "status").Result()
		if err != nil {
			return false, err
		}
		return a == "ONLINE" && b == "OFFLINE", err2
	}); err != nil {
		t.Fatal(err)
	}
	var grants int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM driver_region_authorizations WHERE driver_id=$1 AND administrative_region_id=$2 AND active`, f.driver, f.destinationRegion).Scan(&grants); err != nil || grants != 0 {
		t.Fatal("destination grant fixture already authorized")
	}
	// Completion alone does not bypass the existing advisory reservation TTL.
	// Wait for normal eligibility instead of deleting a live owner in a fixture.
	if err := stage84Eventually(ctx, func() (bool, error) {
		n, err := rdb.Exists(ctx, "driver:lock:"+f.driver.String()).Result()
		return n == 0, err
	}); err != nil {
		t.Fatal("prior reservation did not expire before driver reuse")
	}
	token := stage84Token(f.driver, f.secret)
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(f.api1, "http")+"/ws/driver", http.Header{"Authorization": []string{"Bearer " + token}})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	var welcome struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	if err := conn.ReadJSON(&welcome); err != nil || welcome.Type != "driver.location.session" {
		t.Fatal("movement socket welcome failed")
	}
	status, _ := stage84PostJSON(ctx, f.api2+"/driver/location", map[string]any{"lat": f.lat, "lng": f.lng, "accuracy": 5, "seq": 1, "instance_id": welcome.Data["instance_id"], "session_id": welcome.Data["session_id"]}, token)
	if status != 202 {
		t.Fatal("cross-market GPS not accepted")
	}
	cell, err := rdb.Get(ctx, "driver:h3_cell:"+f.driver.String()).Result()
	if err != nil || !rdb.SIsMember(ctx, "drivers:h3:"+cell, f.driver.String()).Val() {
		t.Fatal("moved driver absent from geographic discovery")
	}
	status, body := stage84PostJSON(ctx, f.api2+"/rides", map[string]any{"rider_id": uuid.New(), "pickup_latitude": f.lat, "pickup_longitude": f.lng, "destination_latitude": f.lat, "destination_longitude": f.lng}, "")
	var requested struct {
		RideID string `json:"ride_id"`
	}
	if status != 201 || json.Unmarshal(body, &requested) != nil || requested.RideID == "" {
		t.Fatal("movement ride creation failed")
	}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for _, q := range []string{`DELETE FROM ride_driver_offers WHERE ride_id=$1`, `DELETE FROM outbox_events WHERE aggregate_id=$1`, `DELETE FROM rides WHERE id=$1`} {
			_, _ = db.ExecContext(cleanup, q, requested.RideID)
		}
	})
	var firstAttempt, offers int
	if err := stage84Eventually(ctx, func() (bool, error) {
		err := db.QueryRowContext(ctx, `SELECT dispatch_attempt,(SELECT count(*) FROM ride_driver_offers WHERE ride_id=$1) FROM rides WHERE id=$1`, requested.RideID).Scan(&firstAttempt, &offers)
		return firstAttempt >= 1, err
	}); err != nil {
		t.Fatal(err)
	}
	if offers != 0 {
		t.Fatal("physical movement conferred unauthorized operating grant")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO driver_region_authorizations(driver_id,administrative_region_id,active) VALUES($1,$2,true)`, f.driver, f.destinationRegion); err != nil {
		t.Fatal(err)
	}
	var received struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	for {
		if err := conn.ReadJSON(&received); err != nil {
			t.Fatal("authorized durable retry offer not received")
		}
		if received.Type == "ride.offer.received" && received.Data["ride_id"] == requested.RideID {
			break
		}
	}
	var generation int
	if _, err := fmt.Sscan(received.Data["matching_generation"], &generation); err != nil || generation <= firstAttempt {
		t.Fatal("movement retry did not advance generation")
	}
	if err := conn.WriteJSON(map[string]any{"type": "ride.offer.ack", "ride_id": requested.RideID, "driver_id": f.driver, "matching_generation": generation}); err != nil {
		t.Fatal(err)
	}
	lifecycle := stage84ScopedToken(f.driver, f.secret, "rideforge-driver-lifecycle")
	if status, _ := stage84PostJSON(ctx, f.api2+"/driver/rides/accept", map[string]any{"ride_id": requested.RideID}, lifecycle); status != 202 {
		t.Fatal("moved authorized driver acceptance failed")
	}
	if err := stage84Eventually(ctx, func() (bool, error) {
		var driver sql.NullString
		err := db.QueryRowContext(ctx, `SELECT driver_id FROM rides WHERE id=$1 AND status='ACCEPTED'`, requested.RideID).Scan(&driver)
		if err == sql.ErrNoRows {
			return false, nil
		}
		return driver.Valid && driver.String == f.driver.String(), err
	}); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"arrive", "start", "complete"} {
		if status, _ := stage84PostJSON(ctx, f.api1+"/driver/rides/"+op, map[string]any{"ride_id": requested.RideID}, lifecycle); status != 200 {
			t.Fatalf("moved driver %s=%d", op, status)
		}
	}
	if err := stage84Eventually(ctx, func() (bool, error) {
		active, err := rdb.HGet(ctx, "demand:ride:"+requested.RideID, "active").Result()
		return active == "0", err
	}); err != nil {
		t.Fatal(err)
	}
	if err := stage84Eventually(ctx, func() (bool, error) {
		var drained bool
		err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM outbox_events e WHERE aggregate_id=$1 AND event_type='ride.completed' AND published AND EXISTS(SELECT 1 FROM processed_events p WHERE p.event_id=(e.payload->>'id')::uuid AND p.consumer_name='matching-service') AND EXISTS(SELECT 1 FROM processed_events p WHERE p.event_id=(e.payload->>'id')::uuid AND p.consumer_name='demand-projection'))`, requested.RideID).Scan(&drained)
		return drained, err
	}); err != nil {
		t.Fatal(err)
	}
	result := map[string]any{"ride_id": requested.RideID, "geographically_present_without_grant": true, "unauthorized_offers_before_grant": offers, "first_attempt": firstAttempt, "authorized_offer_generation": generation, "completed": true, "terminal_demand_inactive": true}
	if path := os.Getenv("STAGE85C_MOVEMENT_RESULT"); path != "" {
		data, _ := json.MarshalIndent(result, "", "  ")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
