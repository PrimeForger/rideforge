//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	_ "github.com/lib/pq"
	goredis "github.com/redis/go-redis/v9"
)

// This test targets the four separately running Stage 8.4 Compose processes.
func TestStage84RealAPIWorkerOfferFlow(t *testing.T) {
	api1, api2 := os.Getenv("STAGE84_API1_URL"), os.Getenv("STAGE84_API2_URL")
	dsn, redisAddr := os.Getenv("POSTGRES_TEST_DSN"), os.Getenv("REDIS_TEST_ADDR")
	secret := os.Getenv("DRIVER_WS_JWT_SECRET")
	if api1 == "" || api2 == "" || dsn == "" || redisAddr == "" || secret == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_STAGE84_TESTS") == "1" {
			t.Fatal("Stage 8.4 URLs, PostgreSQL, Redis and JWT secret are required")
		}
		t.Skip("Stage 8.4 four-process topology is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rdb := goredis.NewClient(&goredis.Options{Addr: redisAddr})
	defer rdb.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{api1, api2} {
		response, err := http.Get(url + "/metrics")
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("API %s returned %d", url, response.StatusCode)
		}
	}
	id := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO drivers (id, status, status_revision) VALUES ($1, 'OFFLINE', 0)`, id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM drivers WHERE id=$1`, id)
	})
	stage84SetupSyntheticGeography(t, db, id)
	status, _ := stage84PostJSON(ctx, api1+"/driver/online", map[string]any{"driver_id": id, "lat": 17.385, "lng": 78.4867}, "")
	if status != http.StatusAccepted {
		t.Fatalf("go online status=%d", status)
	}
	if err := stage84Eventually(ctx, func() (bool, error) {
		value, err := rdb.HGet(ctx, "driver:"+id.String(), "status").Result()
		return value == "ONLINE", err
	}); err != nil {
		t.Fatalf("online projection: %v", err)
	}
	token := stage84Token(id, secret)
	header := http.Header{"Authorization": []string{"Bearer " + token}}
	ws, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(api2, "http")+"/ws/driver", header)
	if err != nil {
		t.Fatalf("API 2 WebSocket: %v, response=%v", err, response)
	}
	defer ws.Close()
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var welcome struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	if err := ws.ReadJSON(&welcome); err != nil {
		t.Fatal(err)
	}
	if welcome.Type != "driver.location.session" {
		t.Fatalf("welcome=%+v", welcome)
	}
	status, _ = stage84PostJSON(ctx, api1+"/driver/location", map[string]any{
		"driver_id": id, "lat": 17.385, "lng": 78.4867, "accuracy": 5, "speed": 0, "bearing": 0,
		"seq": 1, "instance_id": welcome.Data["instance_id"], "session_id": welcome.Data["session_id"],
	}, token)
	if status != http.StatusAccepted {
		t.Fatalf("cross-API location status=%d", status)
	}
	var cell string
	if err := stage84Eventually(ctx, func() (bool, error) {
		var err error
		cell, err = rdb.Get(ctx, "driver:h3_cell:"+id.String()).Result()
		return cell != "", err
	}); err != nil {
		t.Fatalf("H3 projection: %v", err)
	}
	if !rdb.SIsMember(ctx, "drivers:h3:"+cell, id.String()).Val() {
		t.Fatal("driver missing from H3 cell")
	}
	if ready := os.Getenv("STAGE85C_ROUTE_READY"); ready != "" {
		if err := os.WriteFile(ready, []byte("connected before request"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := stage84Eventually(ctx, func() (bool, error) { _, err := os.Stat(os.Getenv("STAGE85C_ROUTE_RELEASE")); return err == nil, nil }); err != nil {
			t.Fatal(err)
		}
	}
	rideRequestStarted := time.Now()
	status, body := stage84PostJSON(ctx, api1+"/rides", map[string]any{
		"rider_id": uuid.New(), "pickup_latitude": 17.385, "pickup_longitude": 78.4867,
		"destination_latitude": 17.385, "destination_longitude": 78.4867,
	}, "")
	if status != http.StatusCreated {
		t.Fatalf("create ride status=%d body=%s", status, body)
	}
	var created struct {
		RideID string `json:"ride_id"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM ride_driver_offers WHERE ride_id=$1`, created.RideID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM outbox_events WHERE aggregate_id=$1`, created.RideID)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM rides WHERE id=$1`, created.RideID)
	})
	_ = ws.SetReadDeadline(time.Now().Add(20 * time.Second))
	var offer struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	if err := ws.ReadJSON(&offer); err != nil {
		t.Fatalf("offer from worker to API 2: %v", err)
	}
	if offer.Type != "ride.offer.received" || offer.Data["ride_id"] != created.RideID {
		t.Fatalf("offer=%+v", offer)
	}
	t.Logf("ride request to cross-API WebSocket offer: %s", time.Since(rideRequestStarted))
	if path := os.Getenv("STAGE85C_ROUTE_RECEIVED"); path != "" {
		if time.Since(rideRequestStarted) > 5*time.Second {
			t.Fatal("connected recovery exceeded five-second fixture budget")
		}
		data, _ := json.Marshal(map[string]any{"ride_id": created.RideID, "received_utc": time.Now().UTC(), "request_to_offer_ms": float64(time.Since(rideRequestStarted)) / float64(time.Millisecond)})
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		// The ordinary regression continues with a new connection. Wait for
		// subscriber readiness restoration after proving existing-socket recovery.
		if err := stage84Eventually(ctx, func() (bool, error) {
			_, err := os.Stat(os.Getenv("STAGE85C_ROUTE_RELEASE") + ".restored")
			return err == nil, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	if os.Getenv("STAGE84_EXPECT_API2_STOP") == "1" {
		probeURL, marker := os.Getenv("STAGE84_API2_PROBE_URL"), os.Getenv("STAGE84_OFFER_READY_FILE")
		if probeURL == "" || marker == "" {
			t.Fatal("API failover test requires STAGE84_API2_PROBE_URL and STAGE84_OFFER_READY_FILE")
		}
		if err := os.WriteFile(marker, []byte(created.RideID), 0600); err != nil {
			t.Fatal(err)
		}
		if err := stage84Eventually(ctx, func() (bool, error) {
			probeCtx, done := context.WithTimeout(ctx, time.Second)
			defer done()
			req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, probeURL+"/readyz", nil)
			if err != nil {
				return false, err
			}
			response, err := http.DefaultClient.Do(req)
			if err != nil {
				return true, nil
			}
			response.Body.Close()
			return response.StatusCode != http.StatusOK, nil
		}); err != nil {
			t.Fatalf("API 2 did not stop: %v", err)
		}
	}
	_ = ws.Close()
	reconnected, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(api1, "http")+"/ws/driver", header)
	if err != nil {
		t.Fatalf("reconnect on API 1: %v, response=%v", err, response)
	}
	defer reconnected.Close()
	_ = reconnected.SetReadDeadline(time.Now().Add(5 * time.Second))
	var newWelcome struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	if err := reconnected.ReadJSON(&newWelcome); err != nil {
		t.Fatal(err)
	}
	if newWelcome.Data["session_id"] == welcome.Data["session_id"] || newWelcome.Data["instance_id"] == welcome.Data["instance_id"] {
		t.Fatalf("reconnect did not change owner and session: old=%+v new=%+v", welcome, newWelcome)
	}
	owner, err := rdb.Get(ctx, "driver:session:"+id.String()).Result()
	if err != nil || owner != newWelcome.Data["instance_id"]+":"+newWelcome.Data["session_id"] {
		t.Fatalf("new session owner=%q err=%v", owner, err)
	}
	var recovered struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	if err := reconnected.ReadJSON(&recovered); err != nil {
		t.Fatalf("pending offer recovery: %v", err)
	}
	if recovered.Type != "ride.offer.received" || recovered.Data["ride_id"] != created.RideID {
		t.Fatalf("recovered offer=%+v", recovered)
	}
	if os.Getenv("STAGE84_EXPECT_API2_STOP") != "1" {
		staleStatus, _ := stage84PostJSON(ctx, api2+"/driver/location", map[string]any{
			"driver_id": id, "lat": 17.385, "lng": 78.4867, "accuracy": 5, "speed": 0, "bearing": 0,
			"seq": 2, "instance_id": welcome.Data["instance_id"], "session_id": welcome.Data["session_id"],
		}, token)
		if staleStatus != http.StatusConflict {
			t.Fatalf("old session location status=%d, want conflict", staleStatus)
		}
	}
	var generation int
	if _, err := fmt.Sscan(recovered.Data["matching_generation"], &generation); err != nil {
		t.Fatal(err)
	}
	if err := reconnected.WriteJSON(map[string]any{"type": "ride.offer.ack", "ride_id": created.RideID,
		"driver_id": id.String(), "matching_generation": generation}); err != nil {
		t.Fatal(err)
	}
	status, body = stage84PostJSON(ctx, api1+"/driver/rides/accept", map[string]any{"ride_id": created.RideID, "driver_id": id.String()}, stage84ScopedToken(id, secret, "rideforge-driver-lifecycle"))
	if status != http.StatusAccepted {
		t.Fatalf("accept command status=%d body=%s", status, body)
	}
	if err := stage84Eventually(ctx, func() (bool, error) {
		var assigned sql.NullString
		err := db.QueryRowContext(ctx, `SELECT driver_id FROM rides WHERE id=$1`, created.RideID).Scan(&assigned)
		return assigned.Valid && assigned.String == id.String(), err
	}); err != nil {
		t.Fatalf("authoritative assignment: %v", err)
	}
}

func stage84PostJSON(ctx context.Context, url string, payload any, token string) (int, []byte) {
	data, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return 0, []byte(err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, []byte(err.Error())
	}
	defer response.Body.Close()
	var body bytes.Buffer
	_, _ = body.ReadFrom(response.Body)
	return response.StatusCode, body.Bytes()
}

func stage84Eventually(ctx context.Context, check func() (bool, error)) error {
	for ctx.Err() == nil {
		ok, err := check()
		if ok {
			return nil
		}
		if err != nil && err != goredis.Nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return ctx.Err()
}

func stage84Token(id uuid.UUID, secret string) string {
	return stage84ScopedToken(id, secret, "rideforge-driver-ws")
}

func stage84ScopedToken(id uuid.UUID, secret, audience string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]any{"sub": id.String(), "aud": audience, "exp": time.Now().Add(time.Minute).Unix()})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	unsigned := header + "." + payload
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(unsigned))
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func stage84SetupSyntheticGeography(t *testing.T, db *sql.DB, driverID uuid.UUID) {
	t.Helper()
	ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	country, region, area, route := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	boundary := `MULTIPOLYGON(((78.3 17.2,78.7 17.2,78.7 17.6,78.3 17.6,78.3 17.2)))`
	for _, step := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO countries (id,code,name) VALUES ($1,$2,$2)`, []any{country, country.String()}},
		{`INSERT INTO administrative_regions (id,country_id,code,name,boundary)
			VALUES ($1,$2,$3,$3,ST_Multi(ST_GeomFromText($4,4326)))`, []any{region, country, region.String(), boundary}},
		{`INSERT INTO service_areas (id,name,boundary,status)
			VALUES ($1,$2,ST_Multi(ST_GeomFromText($3,4326)),'ACTIVE')`, []any{area, area.String(), boundary}},
		{`INSERT INTO service_area_routes (id,origin_area_id,destination_area_id,active) VALUES ($1,$2,$2,true)`, []any{route, area}},
		{`INSERT INTO driver_region_authorizations (driver_id,administrative_region_id,active) VALUES ($1,$2,true)`, []any{driverID, region}},
	} {
		if _, err := db.ExecContext(ctx, step.query, step.args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM driver_region_authorizations WHERE driver_id=$1 AND administrative_region_id=$2`, driverID, region)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM service_area_routes WHERE id=$1`, route)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM service_areas WHERE id=$1`, area)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM administrative_regions WHERE id=$1`, region)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM countries WHERE id=$1`, country)
	})
}
