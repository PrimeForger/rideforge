//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/ashadashraf/ride-hail-app/internal/testsupport/firebasefixture"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	goredis "github.com/redis/go-redis/v9"
)

func TestStage9FirebaseDistributedSecurity(t *testing.T) {
	if os.Getenv("RIDEFORGE_REQUIRE_STAGE9_TESTS") != "1" {
		t.Skip("actual Stage 9 API/worker deployment not requested")
	}
	api1, api2 := os.Getenv("STAGE9_API1_URL"), os.Getenv("STAGE9_API2_URL")
	host := os.Getenv("FIREBASE_AUTH_EMULATOR_HOST")
	if api1 == "" || api2 == "" || host == "" {
		t.Fatal("Stage 9 deployment and emulator required")
	}
	if os.Getenv("STAGE9_ALLOW_DISPOSABLE_REDIS_LOSS") != "1" {
		t.Fatal("explicit STAGE9_ALLOW_DISPOSABLE_REDIS_LOSS=1 required for isolated Redis loss test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, err := sql.Open("postgres", os.Getenv("POSTGRES_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRowContext(ctx, `SELECT current_database()`).Scan(&database); err != nil || !strings.HasPrefix(database, "stage9_") {
		t.Fatal("isolated stage9_ database required", err)
	}
	identity, err := firebasefixture.PhoneIdentity(ctx, host, "demo-rideforge-stage9", time.Now().UnixNano()%1000000000000)
	if err != nil {
		t.Fatal(err)
	}
	post := func(api, path string, payload any, token string, want int) []byte {
		t.Helper()
		code, body := stage84PostJSON(ctx, api+path, payload, token)
		if code != want {
			t.Fatalf("%s returned %d want %d: %s", path, code, want, body)
		}
		return body
	}
	expectClosed := func(conn *websocket.Conn, within time.Duration) {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(within))
		var message any
		err := conn.ReadJSON(&message)
		var timeout net.Error
		if err == nil || (errors.As(err, &timeout) && timeout.Timeout()) {
			t.Fatal("session did not close before bounded deadline", err)
		}
	}
	post(api1, "/rides", map[string]any{}, "", 401)
	post(api1, "/driver/online", map[string]any{}, stage84Token(uuid.New(), "legacy-test-secret-with-at-least-32-bytes"), 401)
	var principal ports.Principal
	body := post(api1, "/accounts/bootstrap", map[string]any{"roles": []string{"admin", "driver"}}, identity.Token, 200)
	if err := json.Unmarshal(body, &principal); err != nil {
		t.Fatal(err)
	}
	if principal.DriverID != uuid.Nil {
		t.Fatal("client roles created a driver")
	}
	var same ports.Principal
	_ = json.Unmarshal(post(api2, "/accounts/bootstrap", nil, identity.Token, 200), &same)
	if same.AccountID != principal.AccountID {
		t.Fatal("cross-API bootstrap diverged")
	}
	post(api1, "/rides", map[string]any{"rider_id": uuid.New(), "pickup_latitude": 17.385, "pickup_longitude": 78.4867, "destination_latitude": 17.39, "destination_longitude": 78.49}, identity.Token, 403)
	driverID := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO drivers(id,account_id,status) VALUES($1,$2,'OFFLINE')`, driverID, principal.AccountID); err != nil {
		t.Fatal(err)
	}
	post(api1, "/driver/online", map[string]any{"lat": 17.385, "lng": 78.4867}, identity.Token, 403)
	if _, err := db.ExecContext(ctx, `UPDATE drivers SET approval_status='APPROVED' WHERE id=$1`, driverID); err != nil {
		t.Fatal(err)
	}
	stage84SetupSyntheticGeography(t, db, driverID)
	post(api1, "/driver/online", map[string]any{"lat": 17.385, "lng": 78.4867}, identity.Token, 202)
	rdb := goredis.NewClient(&goredis.Options{Addr: os.Getenv("REDIS_TEST_ADDR")})
	defer rdb.Close()
	if err := stage84Eventually(ctx, func() (bool, error) {
		value, err := rdb.HGet(ctx, "driver:"+driverID.String(), "status").Result()
		return value == "ONLINE", err
	}); err != nil {
		t.Fatal("online projection", err)
	}
	connect := func(api, token string) (*websocket.Conn, map[string]string) {
		t.Helper()
		conn, resp, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(api, "http")+"/ws/driver", http.Header{"Authorization": []string{"Bearer " + token}})
		if err != nil {
			if resp != nil {
				t.Fatalf("socket status %d", resp.StatusCode)
			}
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
		var welcome struct {
			Type string
			Data map[string]string
		}
		if err := conn.ReadJSON(&welcome); err != nil {
			t.Fatal(err)
		}
		if welcome.Type != "driver.location.session" {
			t.Fatal("missing session")
		}
		return conn, welcome.Data
	}
	first, oldSession := connect(api1, identity.Token)
	gps := func(session map[string]string, seq int) map[string]any {
		return map[string]any{"lat": 17.385, "lng": 78.4867, "accuracy": 5, "speed": 0, "bearing": 0, "seq": seq, "instance_id": session["instance_id"], "session_id": session["session_id"]}
	}
	post(api1, "/driver/location", gps(oldSession, 1), identity.Token, 202)
	mismatch := gps(oldSession, 2)
	mismatch["driver_id"] = uuid.NewString()
	post(api2, "/driver/location", mismatch, identity.Token, 403)
	second, newSession := connect(api2, identity.Token)
	_ = first.Close()
	post(api1, "/driver/location", gps(oldSession, 2), identity.Token, 409)
	post(api1, "/driver/location", gps(newSession, 1), identity.Token, 202)
	originHeaders := http.Header{"Authorization": []string{"Bearer " + identity.Token}, "Origin": []string{"https://unapproved.example"}}
	if c, resp, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(api1, "http")+"/ws/driver", originHeaders); err == nil {
		c.Close()
		t.Fatal("browser origin accepted")
	} else if resp == nil || resp.StatusCode != 403 {
		t.Fatal("wrong origin failure")
	}
	post(api1, "/driver/rides/accept", map[string]any{"ride_id": uuid.New()}, identity.Token, 403)
	post(api1, "/driver/rides/complete", map[string]any{"ride_id": uuid.New(), "driver_id": uuid.New()}, identity.Token, 403)
	// Complete real durable worker-driven rides and reuse the same driver.
	sequence := 1
	for trip := 0; trip < 2; trip++ {
		if trip > 0 {
			nextGPS := time.Now().Add(5 * time.Second)
			if err := stage84Eventually(ctx, func() (bool, error) {
				if time.Now().After(nextGPS) {
					sequence++
					post(api1, "/driver/location", gps(newSession, sequence), identity.Token, 202)
					nextGPS = time.Now().Add(5 * time.Second)
				}
				exists, err := rdb.Exists(ctx, "driver:lock:"+driverID.String()).Result()
				return exists == 0, err
			}); err != nil {
				t.Fatal("bounded reservation TTL before reuse", err)
			}
		}
		var created struct {
			RideID string `json:"ride_id"`
		}
		_ = json.Unmarshal(post(api1, "/rides", map[string]any{"pickup_latitude": 17.385, "pickup_longitude": 78.4867, "destination_latitude": 17.39, "destination_longitude": 78.49}, identity.Token, 201), &created)
		_ = second.SetReadDeadline(time.Now().Add(10 * time.Second))
		var offer struct {
			Type string
			Data map[string]string
		}
		for {
			if err := second.ReadJSON(&offer); err != nil {
				t.Fatal("real worker offer missing", err)
			}
			if offer.Type == "ride.offer.received" && offer.Data["ride_id"] == created.RideID {
				break
			}
		}
		if trip == 0 {
			previousSession := newSession
			replacement, session := connect(api1, identity.Token)
			_ = second.Close()
			second = replacement
			newSession = session
			sequence = 1
			post(api2, "/driver/location", gps(previousSession, 2), identity.Token, 409)
			post(api2, "/driver/location", gps(newSession, 1), identity.Token, 202)
			_ = second.SetReadDeadline(time.Now().Add(8 * time.Second))
			for {
				if err := second.ReadJSON(&offer); err != nil {
					t.Fatal("authenticated pending-offer recovery", err)
				}
				if offer.Type == "ride.offer.received" && offer.Data["ride_id"] == created.RideID {
					break
				}
			}
		}
		generation, _ := strconv.Atoi(offer.Data["matching_generation"])
		if err := second.WriteJSON(map[string]any{"type": "ride.offer.ack", "ride_id": created.RideID, "matching_generation": generation}); err != nil {
			t.Fatal(err)
		}
		post(api2, "/driver/rides/accept", map[string]any{"ride_id": created.RideID}, identity.Token, 202)
		if err := stage84Eventually(ctx, func() (bool, error) {
			var status string
			err := db.QueryRowContext(ctx, `SELECT status FROM rides WHERE id=$1`, created.RideID).Scan(&status)
			return status == "ACCEPTED", err
		}); err != nil {
			t.Fatal("assignment not committed", err)
		}
		sequence++
		post(api1, "/driver/location", gps(newSession, sequence), identity.Token, 202)
		post(api1, "/driver/offline", map[string]any{}, identity.Token, 409)
		sequence++
		post(api2, "/driver/location", gps(newSession, sequence), identity.Token, 202)
		// Operational suspension preserves this existing passenger assignment.
		if trip == 1 {
			if _, err := db.ExecContext(ctx, `UPDATE drivers SET approval_status='SUSPENDED' WHERE id=$1`, driverID); err != nil {
				t.Fatal(err)
			}
			post(api1, "/driver/online", map[string]any{}, identity.Token, 403)
		}
		for _, path := range []string{"/driver/rides/arrive", "/driver/rides/start", "/driver/rides/complete"} {
			post(api2, path, map[string]any{"ride_id": created.RideID}, identity.Token, 200)
		}
		var status string
		if err := db.QueryRowContext(ctx, `SELECT status FROM rides WHERE id=$1`, created.RideID).Scan(&status); err != nil || status != "COMPLETED" {
			t.Fatal("lifecycle did not commit", err)
		}
		if trip == 1 {
			if _, err := db.ExecContext(ctx, `UPDATE drivers SET approval_status='APPROVED' WHERE id=$1`, driverID); err != nil {
				t.Fatal(err)
			}
		}
		if err := stage84Eventually(ctx, func() (bool, error) {
			value, err := rdb.HGet(ctx, "driver:"+driverID.String(), "status").Result()
			return value == "ONLINE", err
		}); err != nil {
			t.Fatal("completion online projection", err)
		}
		sequence++
		post(api1, "/driver/location", gps(newSession, sequence), identity.Token, 202)
	}
	// A forged short lifetime is accepted only by the explicit unsigned emulator contract.
	parts := strings.Split(identity.Token, ".")
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	var claims map[string]any
	_ = json.Unmarshal(payload, &claims)
	claims["exp"] = time.Now().Add(2 * time.Second).Unix()
	payload, _ = json.Marshal(claims)
	short := parts[0] + "." + base64.RawURLEncoding.EncodeToString(payload) + "."
	expiring, _ := connect(api1, short)
	expectClosed(expiring, 6*time.Second)
	_ = second.Close()
	renewed, _ := connect(api2, identity.Token)
	if _, err := db.ExecContext(ctx, `UPDATE accounts SET status='SUSPENDED' WHERE id=$1`, principal.AccountID); err != nil {
		t.Fatal(err)
	}
	// Lose all derived state after the authoritative suspension commits. No
	// invalidation event or Redis cache recovery may restore business access.
	if err := rdb.FlushDB(ctx).Err(); err != nil {
		t.Fatal("disposable Redis loss", err)
	}
	post(api1, "/driver/online", map[string]any{}, identity.Token, 403)
	post(api2, "/driver/online", map[string]any{}, identity.Token, 403)
	expectClosed(renewed, 25*time.Second)
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM accounts WHERE id=$1`, principal.AccountID).Scan(&status); err != nil || status != "SUSPENDED" {
		t.Fatal("authoritative suspension missing", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE accounts SET status='ACTIVE' WHERE id=$1`, principal.AccountID); err != nil {
		t.Fatal(err)
	}
	var recovered ports.Principal
	if err := json.Unmarshal(post(api1, "/accounts/bootstrap", nil, identity.Token, 200), &recovered); err != nil || recovered.AccountID != principal.AccountID {
		t.Fatal("Redis loss changed authoritative identity", err)
	}
	post(api1, "/driver/online", map[string]any{"lat": 17.385, "lng": 78.4867}, identity.Token, 202)
	if err := stage84Eventually(ctx, func() (bool, error) {
		value, err := rdb.HGet(ctx, "driver:"+driverID.String(), "status").Result()
		return value == "ONLINE", err
	}); err != nil {
		t.Fatal("post-loss online projection", err)
	}
	providerSession, recoveredSession := connect(api2, identity.Token)
	post(api1, "/driver/location", gps(newSession, sequence+1), identity.Token, 409)
	post(api2, "/driver/location", gps(recoveredSession, 1), identity.Token, 202)
	revokedAt := time.Now()
	if err := firebasefixture.SetDisabled(ctx, host, "demo-rideforge-stage9", identity.UID); err != nil {
		t.Fatal(err)
	}
	post(api1, "/driver/rides/accept", map[string]any{"ride_id": uuid.New()}, identity.Token, 401)
	expectClosed(providerSession, 60*time.Second)
	t.Logf("Provider-disabled socket detection: %s (emulator only)", time.Since(revokedAt))
	if err := stage84Eventually(ctx, func() (bool, error) {
		var expired, revoked int
		err := db.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE event_type='session_expired'),count(*) FILTER(WHERE event_type='session_revoked') FROM security_audit_records WHERE account_id=$1`, principal.AccountID).Scan(&expired, &revoked)
		return expired > 0 && revoked > 0, err
	}); err != nil {
		t.Fatal("session security audit records missing", err)
	}
	t.Log("Verified real two-API Firebase-emulator mapping, identity denial, approval, session replacement, origins, expiry, renewal, Redis loss/recovery and account suspension; no managed-provider claim.")
}
