//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	goredis "github.com/redis/go-redis/v9"
)

// This opt-in probe continues the actual smoke driver's history. SQL is read-only;
// every transition and location/session change uses the application interfaces.
func TestStage853LifecycleProbe(t *testing.T) {
	if os.Getenv("STAGE853_PROBE") != "1" {
		t.Skip("set STAGE853_PROBE=1 against the disposable smoke fixture")
	}
	if os.Getenv("STAGE85B_DISPOSABLE") != "1" {
		t.Fatal("STAGE85B_DISPOSABLE=1 is required for synthetic lifecycle probes")
	}
	limit := 2 * time.Minute
	if os.Getenv("STAGE85C_LONG_RECOVERY") == "1" {
		limit = 8 * time.Minute
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	api1, api2 := os.Getenv("STAGE84_API1_URL"), os.Getenv("STAGE84_API2_URL")
	secret := os.Getenv("DRIVER_WS_JWT_SECRET")
	id := baselineID(4201, "driver", 0)
	if raw := os.Getenv("STAGE853_PROBE_DRIVER"); raw != "" {
		var err error
		id, err = uuid.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("postgres", os.Getenv("POSTGRES_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rdb := goredis.NewClient(&goredis.Options{Addr: os.Getenv("REDIS_TEST_ADDR")})
	defer rdb.Close()
	var lat, lng float64
	if err := db.QueryRowContext(ctx, `SELECT pickup_latitude,pickup_longitude FROM rides WHERE driver_id=$1 AND status='COMPLETED' ORDER BY created_at DESC LIMIT 1`, id).Scan(&lat, &lng); err != nil {
		t.Fatal(err)
	}
	observations := &baselineObservations{limit: 2000}
	post := func(api, path string, payload any, token string, want int) {
		status, _ := baselineMeasuredPost(ctx, observations, strings.TrimPrefix(path, "/driver/rides/"), api+path, payload, token, time.Time{})
		if status != want {
			t.Fatalf("%s status %d, want %d", path, status, want)
		}
	}
	post(api1, "/driver/online", map[string]any{"driver_id": id, "lat": lat, "lng": lng}, "", 202)
	var expectedRevision string
	if err := db.QueryRowContext(ctx, `SELECT status_revision::text FROM drivers WHERE id=$1`, id).Scan(&expectedRevision); err != nil {
		t.Fatal(err)
	}
	if err := stage84Eventually(ctx, func() (bool, error) {
		values, err := rdb.HMGet(ctx, "driver:"+id.String(), "status", "status_revision").Result()
		return len(values) == 2 && values[0] == "ONLINE" && values[1] == expectedRevision, err
	}); err != nil {
		t.Fatal(err)
	}
	wsToken := stage84Token(id, secret)
	commandToken := stage84ScopedToken(id, secret, "rideforge-driver-lifecycle")
	ws, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(api2, "http")+"/ws/driver", http.Header{"Authorization": []string{"Bearer " + wsToken}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(100 * time.Second))
	var welcome struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	if err := ws.ReadJSON(&welcome); err != nil {
		t.Fatal(err)
	}
	location := func(seq int, session map[string]string, want int) {
		post(api1, "/driver/location", map[string]any{"lat": lat, "lng": lng, "accuracy": 5, "speed": 0, "bearing": 0, "seq": seq, "instance_id": session["instance_id"], "session_id": session["session_id"]}, wsToken, want)
	}
	location(1, welcome.Data, 202)
	var old string
	if err := db.QueryRowContext(ctx, `SELECT id FROM rides WHERE driver_id=$1 AND status='COMPLETED' ORDER BY created_at DESC LIMIT 1`, id).Scan(&old); err != nil {
		t.Fatal(err)
	}
	status, body := stage84PostJSON(ctx, api1+"/rides", map[string]any{"rider_id": uuid.New(), "pickup_latitude": lat, "pickup_longitude": lng, "destination_latitude": lat + .01, "destination_longitude": lng + .01}, "")
	var requested struct {
		RideID string `json:"ride_id"`
	}
	if status != 201 || json.Unmarshal(body, &requested) != nil {
		t.Fatal("ride creation failed")
	}
	for {
		var offer struct {
			Type string         `json:"type"`
			Data map[string]any `json:"data"`
		}
		if err := ws.ReadJSON(&offer); err != nil {
			t.Fatal(err)
		}
		if offer.Type != "ride.offer.received" {
			continue
		}
		if fmt.Sprint(offer.Data["ride_id"]) != requested.RideID {
			continue
		}
		generation, _ := strconv.Atoi(fmt.Sprint(offer.Data["matching_generation"]))
		if err := ws.WriteJSON(map[string]any{"type": "ride.offer.ack", "ride_id": requested.RideID, "driver_id": id, "matching_generation": generation}); err != nil {
			t.Fatal(err)
		}
		break
	}
	request := map[string]any{"ride_id": requested.RideID}
	post(api1, "/driver/rides/accept", request, commandToken, 202)
	if err := stage84Eventually(ctx, func() (bool, error) {
		var s string
		err := db.QueryRowContext(ctx, `SELECT status FROM rides WHERE id=$1`, requested.RideID).Scan(&s)
		return s == "ACCEPTED", err
	}); err != nil {
		t.Fatal(err)
	}
	post(api1, "/driver/online", map[string]any{"driver_id": id, "lat": lat, "lng": lng}, "", 409)
	post(api2, "/driver/rides/complete", request, commandToken, 409)
	post(api2, "/driver/rides/start", request, commandToken, 409)
	post(api2, "/driver/rides/arrive", request, "", 401)
	post(api2, "/driver/rides/arrive", request, wsToken, 401)
	post(api2, "/driver/rides/arrive", request, stage84ScopedToken(uuid.New(), secret, "rideforge-driver-lifecycle"), 403)
	var beforeRevision, afterRevision int64
	if err := db.QueryRowContext(ctx, `SELECT status_revision FROM drivers WHERE id=$1`, id).Scan(&beforeRevision); err != nil {
		t.Fatal(err)
	}
	post(api2, "/driver/rides/complete", map[string]any{"ride_id": old}, commandToken, 200)
	if err := db.QueryRowContext(ctx, `SELECT status_revision FROM drivers WHERE id=$1`, id).Scan(&afterRevision); err != nil {
		t.Fatal(err)
	}
	if beforeRevision != afterRevision {
		t.Fatal("old completion changed newer assignment revision")
	}
	post(api2, "/driver/rides/arrive", request, commandToken, 200)
	var version, duplicateVersion int
	db.QueryRowContext(ctx, `SELECT version FROM rides WHERE id=$1`, requested.RideID).Scan(&version)
	post(api1, "/driver/rides/arrive", request, commandToken, 200)
	db.QueryRowContext(ctx, `SELECT version FROM rides WHERE id=$1`, requested.RideID).Scan(&duplicateVersion)
	if version != duplicateVersion {
		t.Fatal("duplicate arrival changed version")
	}
	post(api1, "/driver/rides/start", request, commandToken, 200)
	if err := stage84Eventually(ctx, func() (bool, error) {
		s, err := rdb.HGet(ctx, "driver:"+id.String(), "status").Result()
		return s == "BUSY", err
	}); err != nil {
		t.Fatal(err)
	}
	location(2, welcome.Data, 202)
	if rdb.SIsMember(ctx, "drivers:online", id.String()).Val() || rdb.ZScore(ctx, "drivers:geo", id.String()).Err() != goredis.Nil || rdb.Exists(ctx, "driver:h3_cell:"+id.String()).Val() != 0 {
		t.Fatal("BUSY GPS exposed available supply")
	}

	// Replace the live authenticated socket while STARTED, then prove the old
	// location writer is fenced and the replacement can track without supply.
	reconnected, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(api1, "http")+"/ws/driver", http.Header{"Authorization": []string{"Bearer " + wsToken}})
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	var newWelcome struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	if err := reconnected.ReadJSON(&newWelcome); err != nil {
		t.Fatal(err)
	}
	location(3, welcome.Data, 409)
	location(1, newWelcome.Data, 202)
	if rdb.SIsMember(ctx, "drivers:online", id.String()).Val() || rdb.Exists(ctx, "driver:h3_cell:"+id.String()).Val() != 0 {
		t.Fatal("trip reconnect restored supply")
	}
	welcome.Data = newWelcome.Data
	if ready := os.Getenv("STAGE853_PROBE_READY"); ready != "" {
		data, _ := json.Marshal(map[string]string{"ride_id": requested.RideID, "driver_id": id.String()})
		if err := os.WriteFile(ready, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := stage84Eventually(ctx, func() (bool, error) { _, err := os.Stat(os.Getenv("STAGE853_PROBE_RELEASE")); return err == nil, nil }); err != nil {
			t.Fatal(err)
		}
	}
	// Long failure probes wait for the unchanged periodic recovery interval.
	// Mint fresh synthetic test credentials after the external recovery barrier.
	wsToken = stage84Token(id, secret)
	commandToken = stage84ScopedToken(id, secret, "rideforge-driver-lifecycle")
	if os.Getenv("STAGE85C_LONG_RECOVERY") == "1" {
		fresh, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(api2, "http")+"/ws/driver", http.Header{"Authorization": []string{"Bearer " + wsToken}})
		if err != nil {
			t.Fatal("post-loss authenticated reconnect failed")
		}
		defer fresh.Close()
		_ = fresh.SetReadDeadline(time.Now().Add(5 * time.Second))
		var restored struct {
			Type string            `json:"type"`
			Data map[string]string `json:"data"`
		}
		if err := fresh.ReadJSON(&restored); err != nil || restored.Type != "driver.location.session" {
			t.Fatal("post-loss session welcome failed")
		}
		location(4, welcome.Data, 409)
		location(1, restored.Data, 202)
		if rdb.SIsMember(ctx, "drivers:online", id.String()).Val() || rdb.ZScore(ctx, "drivers:geo", id.String()).Err() != goredis.Nil || rdb.Exists(ctx, "driver:h3_cell:"+id.String()).Val() != 0 {
			t.Fatal("post-loss BUSY tracking restored available supply")
		}
		welcome.Data = restored.Data
	}
	post(api2, "/driver/rides/complete", request, commandToken, 200)
	var terminal string
	if err := db.QueryRowContext(ctx, `SELECT status FROM rides WHERE id=$1`, requested.RideID).Scan(&terminal); err != nil || terminal != "COMPLETED" {
		t.Fatal("completion not authoritative")
	}
	if done := os.Getenv("STAGE853_PROBE_COMMITTED"); done != "" {
		if err := os.WriteFile(done, []byte(requested.RideID), 0600); err != nil {
			t.Fatal(err)
		}
		if err := stage84Eventually(ctx, func() (bool, error) { _, err := os.Stat(os.Getenv("STAGE853_PROBE_RECOVERED")); return err == nil, nil }); err != nil {
			t.Fatal(err)
		}
	}
	// Re-establish current location evidence after interruption/session replacement.
	var replacement map[string]string
	status, body = stage84PostJSON(ctx, api1+"/driver/location/session", map[string]any{}, wsToken)
	if status != 201 || json.Unmarshal(body, &replacement) != nil {
		t.Fatalf("replacement session status %d", status)
	}
	location(3, welcome.Data, 409)
	if err := stage84Eventually(ctx, func() (bool, error) {
		s, err := rdb.HGet(ctx, "driver:"+id.String(), "status").Result()
		return s == "ONLINE", err
	}); err != nil {
		t.Fatal(err)
	}
	location(1, replacement, 202)
	if !rdb.SIsMember(ctx, "drivers:online", id.String()).Val() {
		t.Fatal("fresh GPS did not restore matching eligibility")
	}
	post(api1, "/driver/rides/complete", request, commandToken, 200)
	post(api1, "/driver/rides/arrive", request, commandToken, 409)
	post(api1, "/driver/rides/start", request, commandToken, 409)
	var n, completed int
	db.QueryRowContext(ctx, `SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='ride.completed'`, requested.RideID).Scan(&n)
	db.QueryRowContext(ctx, `SELECT count(*) FROM rides WHERE driver_id=$1 AND status='COMPLETED'`, id).Scan(&completed)
	if n != 1 {
		t.Fatalf("effective completion events %d", n)
	}
	requestObservations, _ := observations.snapshot()
	result := map[string]any{"trip_reconnect_verified": true, "request_observations": requestObservations, "ride_id": requested.RideID, "driver_id": id, "terminal": terminal, "same_driver_total_completed": completed, "busy_gps_accepted": true, "busy_excluded_from_supply": true, "old_completion_preserved_revision": beforeRevision == afterRevision, "duplicate_arrival_preserved_version": version == duplicateVersion, "completion_event_count": n, "fresh_replacement_session_restored_supply": true}
	post(api1, "/driver/offline", map[string]any{"driver_id": id}, "", 202)
	if path := os.Getenv("STAGE853_PROBE_RESULT"); path != "" {
		data, _ := json.MarshalIndent(result, "", "  ")
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
