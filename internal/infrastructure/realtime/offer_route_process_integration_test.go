package realtime_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	applicationdriver "github.com/ashadashraf/ride-hail-app/internal/application/driver"
	applicationlocation "github.com/ashadashraf/ride-hail-app/internal/application/location"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	appgeo "github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/realtime"
	redisinfra "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/testsupport/identityfixture"
	"github.com/ashadashraf/ride-hail-app/internal/transport/http/handlers"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	goredis "github.com/redis/go-redis/v9"
)

const processTestSecret = "rideforge-stage-8-3a-test-key-32-bytes-minimum"

// This helper is executed in a separate OS process for each API instance.
func TestOfferRouteProcessHelper(t *testing.T) {
	if os.Getenv("RIDEFORGE_OFFER_HELPER") != "1" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db, err := postgres.NewDB(ctx, os.Getenv("RIDEFORGE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rc, err := redisinfra.NewClient(os.Getenv("RIDEFORGE_TEST_REDIS_ADDR"))
	if err != nil {
		t.Fatal(err)
	}
	defer rc.GetRaw().Close()
	instanceID := uuid.New()
	registry := redisinfra.NewDriverSessionRegistry(rc, time.Minute)
	telemetry := redisinfra.NewOfferDeliveryTelemetry(rc, time.Minute)
	offers := postgres.NewOfferDeliveryRepository(db)
	bus := realtime.NewOfferRouteBus(rc)
	hub := realtime.NewHub()
	cache := redisinfra.NewDriverCache(rc, redisinfra.DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	h3 := appgeo.NewH3Service(8, 1)
	locationService := applicationlocation.NewDriverLocationService(cache, h3, &config.Config{Realtime: config.RealtimeConfig{MaxLocationAccuracyMeters: 100}, H3: config.H3Config{Enabled: true, DriverCellTTLSeconds: 90}})
	driverService := applicationdriver.NewDriverService(nil, nil, nil, locationService)
	driverHandler := handlers.NewDriverHandler(driverService, nil, nil, registry, instanceID, processTestSecret)
	subscriber := realtime.NewOfferRouteSubscriber(instanceID, bus, registry, hub, offers, telemetry, realtime.NewUnavailablePushNotifier())
	if err := subscriber.Start(ctx); err != nil {
		t.Fatal(err)
	}
	go subscriber.Run(ctx)
	ws := handlers.NewWebSocketHandler(hub, redisinfra.NewGeoService(rc), cache, locationService, registry, subscriber, offers, telemetry, instanceID, processTestSecret, &config.RealtimeConfig{MaxLocationAccuracyMeters: 100})
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", ws.DriverSocket)
	mux.HandleFunc("/driver/location/session", driverHandler.CreateLocationSession)
	mux.HandleFunc("/driver/location", driverHandler.UpdateLocation)
	server := httptest.NewServer(mux)
	defer server.Close()
	fmt.Printf("READY %s %s\n", server.URL, instanceID)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

type processAPI struct {
	url        string
	instanceID uuid.UUID
	cancel     context.CancelFunc
	cmd        *exec.Cmd
}

func startProcessAPI(t *testing.T) processAPI {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestOfferRouteProcessHelper$", "-test.v")
	cmd.Env = append(os.Environ(), "RIDEFORGE_OFFER_HELPER=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdin.Close(); cancel(); _ = cmd.Wait() })
	ready := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "READY ") {
				ready <- line
				return
			}
		}
		ready <- ""
	}()
	select {
	case line := <-ready:
		fields := strings.Fields(line)
		if len(fields) != 3 {
			t.Fatalf("API helper did not start: %q", line)
		}
		id, err := uuid.Parse(fields[2])
		if err != nil {
			t.Fatalf("API helper returned invalid instance ID: %q", line)
		}
		return processAPI{url: fields[1], instanceID: id, cancel: cancel, cmd: cmd}
	case <-time.After(10 * time.Second):
		t.Fatal("API helper readiness timed out")
	}
	return processAPI{}
}

func driverToken(driverID uuid.UUID) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]any{"sub": driverID.String(), "aud": "rideforge-driver-ws", "exp": time.Now().Add(time.Minute).Unix()})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	unsigned := header + "." + payload
	mac := hmac.New(sha256.New, []byte(processTestSecret))
	_, _ = mac.Write([]byte(unsigned))
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func connectDriver(t *testing.T, api processAPI, driverID uuid.UUID) *websocket.Conn {
	t.Helper()
	header := http.Header{"Authorization": []string{"Bearer " + driverToken(driverID)}}
	conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(api.url, "http")+"/ws", header)
	if err != nil {
		t.Fatalf("connect driver: %v, response=%v", err, response)
	}
	t.Cleanup(func() { _ = conn.Close() })
	readLocationSession(t, conn)
	return conn
}

func readLocationSession(t *testing.T, conn *websocket.Conn) redisinfra.DriverSession {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var msg struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	if err := conn.ReadJSON(&msg); err != nil {
		t.Fatal(err)
	}
	if msg.Type != "driver.location.session" || msg.Data["session_id"] == "" || msg.Data["instance_id"] == "" {
		t.Fatalf("missing location session: %+v", msg)
	}
	_ = conn.SetReadDeadline(time.Time{})
	return redisinfra.DriverSession{InstanceID: uuid.MustParse(msg.Data["instance_id"]), SessionID: uuid.MustParse(msg.Data["session_id"])}
}

func connectDriverEventually(t *testing.T, api processAPI, driverID uuid.UUID) *websocket.Conn {
	t.Helper()
	header := http.Header{"Authorization": []string{"Bearer " + driverToken(driverID)}}
	for deadline := time.Now().Add(5 * time.Second); ; {
		conn, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(api.url, "http")+"/ws", header)
		if err == nil {
			t.Cleanup(func() { _ = conn.Close() })
			readLocationSession(t, conn)
			return conn
		}
		if response == nil || response.StatusCode != http.StatusServiceUnavailable || time.Now().After(deadline) {
			t.Fatalf("connect after Redis recovery: %v, response=%v", err, response)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestLocationOrderingAcrossIndependentAPIProcesses(t *testing.T) {
	dsn, redisAddr := os.Getenv("RIDEFORGE_TEST_DATABASE_URL"), os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if dsn == "" || redisAddr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_POSTGRES_TESTS") == "1" || os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_DATABASE_URL and RIDEFORGE_TEST_REDIS_ADDR are required")
		}
		t.Skip("PostgreSQL and Redis test URLs are unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := postgres.NewDB(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rc, err := redisinfra.NewClient(redisAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.GetRaw().Close()
	id := uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO drivers(id,status,status_revision,lat,lng) VALUES($1,'ONLINE',1,0,0)`, id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM drivers WHERE id=$1`, id)
		_, _ = rc.GetRaw().Del(context.Background(), "driver:"+id.String(), "driver:location_session:"+id.String(), "driver:session:"+id.String(), "driver:h3_cell:"+id.String(), "driver:heartbeat:"+id.String()).Result()
	})
	cache := redisinfra.NewDriverCache(rc, redisinfra.DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	if _, err := cache.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	apiA, apiB := startProcessAPI(t), startProcessAPI(t)
	conn := connectDriver(t, apiB, id)
	// connectDriver consumed the welcome; read the current server-issued session.
	route, err := redisinfra.NewDriverSessionRegistry(rc, time.Minute).Lookup(ctx, id)
	if err != nil || route == nil {
		t.Fatalf("WS session missing: %v", err)
	}
	if err := conn.WriteJSON(map[string]any{"type": "driver.location.updated", "lat": 9.9312, "lng": 76.2673, "accuracy": 5, "seq": 100}); err != nil {
		t.Fatal(err)
	}
	readLocationOutcome(t, conn, "accepted")
	token := driverToken(id)
	post := func(api processAPI, session redisinfra.DriverSession, seq int64, lat, lng float64) int {
		body, _ := json.Marshal(map[string]any{"lat": lat, "lng": lng, "accuracy": 5, "seq": seq, "instance_id": session.InstanceID.String(), "session_id": session.SessionID.String()})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, api.url+"/driver/location", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		return res.StatusCode
	}
	if got := post(apiA, *route, 101, 12.9716, 77.5946); got != http.StatusAccepted {
		t.Fatalf("HTTP newer status=%d", got)
	}
	if err := conn.WriteJSON(map[string]any{"type": "driver.location.updated", "lat": 9.9312, "lng": 76.2673, "accuracy": 5, "seq": 100}); err != nil {
		t.Fatal(err)
	}
	readLocationOutcome(t, conn, "stale")
	if got := rc.GetRaw().HGet(ctx, "driver:"+id.String(), "location_seq").Val(); got != "101" {
		t.Fatalf("cross-process seq=%s", got)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, apiA.url+"/driver/location/session", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var next struct {
		InstanceID string `json:"instance_id"`
		SessionID  string `json:"session_id"`
	}
	if err := json.NewDecoder(res.Body).Decode(&next); err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("session status=%d", res.StatusCode)
	}
	newSession := redisinfra.DriverSession{InstanceID: uuid.MustParse(next.InstanceID), SessionID: uuid.MustParse(next.SessionID)}
	if err := conn.WriteJSON(map[string]any{"type": "driver.location.updated", "lat": 9.9312, "lng": 76.2673, "accuracy": 5, "seq": 102}); err != nil {
		t.Fatal(err)
	}
	readLocationOutcome(t, conn, "obsolete_session")
	if got := post(apiA, newSession, 1, 13.0, 77.6); got != http.StatusAccepted {
		t.Fatalf("reset status=%d", got)
	}
	if got := post(apiA, newSession, 1, 13.0, 77.6); got != http.StatusOK {
		t.Fatalf("duplicate status=%d", got)
	}
	// Both servers execute the same Redis script against shared state. Run each
	// ordering, including a delayed older request after the newer one arrives.
	for _, round := range []struct {
		olderSeq, newerSeq int64
		olderDelay         time.Duration
		newLat, newLng     float64
	}{
		{2, 3, 0, 12.1, 77.1},
		{4, 5, 20 * time.Millisecond, 12.2, 77.2},
	} {
		type result struct {
			seq  int64
			code int
			err  error
		}
		results := make(chan result, 2)
		start := make(chan struct{})
		for _, request := range []struct {
			api   processAPI
			seq   int64
			lat   float64
			lng   float64
			delay time.Duration
		}{
			{apiA, round.olderSeq, 11.1, 76.1, round.olderDelay},
			{apiB, round.newerSeq, round.newLat, round.newLng, 0},
		} {
			go func(request struct {
				api   processAPI
				seq   int64
				lat   float64
				lng   float64
				delay time.Duration
			}) {
				<-start
				if request.delay > 0 {
					time.Sleep(request.delay)
				}
				body, _ := json.Marshal(map[string]any{"lat": request.lat, "lng": request.lng, "accuracy": 5, "seq": request.seq, "instance_id": newSession.InstanceID.String(), "session_id": newSession.SessionID.String()})
				req, err := http.NewRequestWithContext(ctx, http.MethodPost, request.api.url+"/driver/location", bytes.NewReader(body))
				if err != nil {
					results <- result{seq: request.seq, err: err}
					return
				}
				req.Header.Set("Authorization", "Bearer "+token)
				response, err := http.DefaultClient.Do(req)
				if err != nil {
					results <- result{seq: request.seq, err: err}
					return
				}
				_ = response.Body.Close()
				results <- result{seq: request.seq, code: response.StatusCode}
			}(request)
		}
		close(start)
		for range 2 {
			got := <-results
			if got.err != nil || (got.code != http.StatusAccepted && got.code != http.StatusConflict) {
				t.Fatalf("concurrent seq %d: status=%d error=%v", got.seq, got.code, got.err)
			}
			if got.seq == round.newerSeq && got.code != http.StatusAccepted {
				t.Fatalf("newer seq %d lost: status=%d", got.seq, got.code)
			}
		}
		if got := rc.GetRaw().HGet(ctx, "driver:"+id.String(), "location_seq").Val(); got != fmt.Sprint(round.newerSeq) {
			t.Fatalf("concurrent final seq=%s", got)
		}
		positions, err := rc.GetRaw().GeoPos(ctx, "drivers:geo", id.String()).Result()
		if err != nil || len(positions) != 1 || positions[0] == nil || positions[0].Latitude < round.newLat-0.001 || positions[0].Latitude > round.newLat+0.001 {
			t.Fatalf("concurrent final GEO=%v error=%v", positions, err)
		}
		cell, err := appgeo.NewH3Service(8, 1).CellForLocation(round.newLat, round.newLng)
		if err != nil {
			t.Fatal(err)
		}
		if got := rc.GetRaw().Get(ctx, "driver:h3_cell:"+id.String()).Val(); got != cell {
			t.Fatalf("concurrent final H3 cell=%s want=%s", got, cell)
		}
		if member := rc.GetRaw().SIsMember(ctx, "drivers:h3:"+cell, id.String()).Val(); !member {
			t.Fatal("newer location missing from H3 cell")
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE drivers SET status='BUSY', status_revision=status_revision+1 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.ApplyStatus(ctx, id, "BUSY", 2); err != nil {
		t.Fatal(err)
	}
	if got := post(apiA, newSession, 6, 14, 78); got != http.StatusAccepted {
		t.Fatalf("BUSY status=%d", got)
	}
	if got := rc.GetRaw().HGet(ctx, "driver:"+id.String(), "location_seq").Val(); got != "6" {
		t.Fatalf("busy tracking did not advance seq=%s", got)
	}
	if rc.GetRaw().ZScore(ctx, "drivers:geo", id.String()).Err() != goredis.Nil || rc.GetRaw().Exists(ctx, "driver:h3_cell:"+id.String()).Val() != 0 || rc.GetRaw().SIsMember(ctx, "drivers:online", id.String()).Val() {
		t.Fatal("BUSY tracking restored matching supply")
	}
}

func readLocationOutcome(t *testing.T, conn *websocket.Conn, want string) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var message struct {
		Type string `json:"type"`
		Data struct {
			Outcome string `json:"outcome"`
		} `json:"data"`
	}
	if err := conn.ReadJSON(&message); err != nil {
		t.Fatal(err)
	}
	if message.Type != "driver.location.result" || message.Data.Outcome != want {
		t.Fatalf("location result=%+v want %s", message, want)
	}
	_ = conn.SetReadDeadline(time.Time{})
}

func TestOfferRouteAcrossIndependentProcessesAndReconnect(t *testing.T) {
	dsn, redisAddr := os.Getenv("RIDEFORGE_TEST_DATABASE_URL"), os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if dsn == "" || redisAddr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_POSTGRES_TESTS") == "1" || os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("PostgreSQL and Redis test URLs are required")
		}
		t.Skip("PostgreSQL and Redis test URLs are unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := postgres.NewDB(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rc, err := redisinfra.NewClient(redisAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.GetRaw().Close()
	driverID, rideID := uuid.New(), uuid.New()
	if _, err := db.ExecContext(ctx, `INSERT INTO drivers (id,status,lat,lng) VALUES ($1,'ONLINE',0,0)`, driverID); err != nil {
		t.Fatal(err)
	}
	identityfixture.ApproveDriver(t, db, driverID)
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM ride_driver_offers WHERE ride_id=$1`, rideID)
		_, _ = db.Exec(`DELETE FROM rides WHERE id=$1`, rideID)
		_, _ = db.Exec(`DELETE FROM drivers WHERE id=$1`, driverID)
	})
	if _, err := db.ExecContext(ctx, `INSERT INTO rides (id,rider_id,pickup_latitude,pickup_longitude,status,version,dispatch_attempt,created_at,updated_at) VALUES ($1,$2,10,20,'MATCHING',0,1,NOW(),NOW())`, rideID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ride_driver_offers (ride_id,driver_id,status,attempt,expires_at) VALUES ($1,$2,'OFFERED',1,clock_timestamp()+interval '1 minute')`, rideID, driverID); err != nil {
		t.Fatal(err)
	}
	apiA, apiB := startProcessAPI(t), startProcessAPI(t)
	connB := connectDriver(t, apiB, driverID)
	registry := redisinfra.NewDriverSessionRegistry(rc, time.Minute)
	for deadline := time.Now().Add(3 * time.Second); ; {
		session, err := registry.Lookup(ctx, driverID)
		if err == nil && session != nil && session.InstanceID == apiB.instanceID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("API B route unavailable: %v, %v", session, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	worker := realtime.NewDriverOfferGateway(registry, realtime.NewOfferRouteBus(rc), postgres.NewOfferDeliveryRepository(db), redisinfra.NewOfferDeliveryTelemetry(rc, time.Minute), realtime.NewUnavailablePushNotifier())
	routeStarted := time.Now()
	if err := worker.SendOffer(ctx, rideID, driverID); err != nil {
		t.Fatal(err)
	}
	_ = connB.SetReadDeadline(time.Now().Add(3 * time.Second))
	var delivered struct {
		Type string            `json:"type"`
		Data map[string]string `json:"data"`
	}
	if err := connB.ReadJSON(&delivered); err != nil {
		t.Fatal(err)
	}
	t.Logf("worker publish to remote WebSocket read: %s", time.Since(routeStarted))
	if delivered.Type != "ride.offer.received" || delivered.Data["ride_id"] != rideID.String() || delivered.Data["matching_generation"] != "1" {
		t.Fatalf("wrong offer payload: %+v", delivered)
	}
	if err := connB.WriteJSON(map[string]any{"type": "ride.offer.ack", "ride_id": rideID.String(), "driver_id": driverID.String(), "matching_generation": 1}); err != nil {
		t.Fatal(err)
	}
	key := "offer:delivery:" + rideID.String() + ":" + driverID.String() + ":1"
	for deadline := time.Now().Add(3 * time.Second); ; {
		value, _ := rc.GetRaw().HGet(ctx, key, "client_acked_at").Result()
		if value != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("client ACK not recorded")
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = connB.Close()
	connA := connectDriver(t, apiA, driverID)
	_ = connA.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := connA.ReadJSON(&delivered); err != nil {
		t.Fatalf("reconnect recovery: %v", err)
	}
	if delivered.Data["ride_id"] != rideID.String() {
		t.Fatalf("recovered wrong offer: %+v", delivered)
	}
	var count int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM ride_driver_offers WHERE ride_id=$1`, rideID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("offer count=%d, %v", count, err)
	}
	// A lost Redis route makes immediate delivery fail truthfully. The durable
	// offer is recovered by the next authenticated session on another process.
	if _, err := db.ExecContext(ctx, `UPDATE ride_driver_offers SET expires_at=clock_timestamp()-interval '1 second' WHERE ride_id=$1`, rideID); err != nil {
		t.Fatal(err)
	}
	secondRide := uuid.New()
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM ride_driver_offers WHERE ride_id=$1`, secondRide)
		_, _ = db.Exec(`DELETE FROM rides WHERE id=$1`, secondRide)
	})
	if _, err := db.ExecContext(ctx, `INSERT INTO rides (id,rider_id,pickup_latitude,pickup_longitude,status,version,dispatch_attempt,created_at,updated_at) VALUES ($1,$2,10,20,'MATCHING',0,1,NOW(),NOW())`, secondRide, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ride_driver_offers (ride_id,driver_id,status,attempt,expires_at) VALUES ($1,$2,'OFFERED',1,clock_timestamp()+interval '1 minute')`, secondRide, driverID); err != nil {
		t.Fatal(err)
	}
	_ = connA.Close()
	if containerName := os.Getenv("RIDEFORGE_TEST_REDIS_RESTART_CONTAINER"); containerName != "" {
		output, err := exec.CommandContext(ctx, "docker", "restart", containerName).CombinedOutput()
		if err != nil {
			t.Fatalf("restart disposable Redis: %v: %s", err, output)
		}
		for deadline := time.Now().Add(5 * time.Second); ; {
			if rc.GetRaw().Ping(ctx).Err() == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("Redis did not recover after restart")
			}
			time.Sleep(20 * time.Millisecond)
		}
	} else if err := rc.GetRaw().Del(ctx, "driver:session:"+driverID.String()).Err(); err != nil {
		t.Fatal(err)
	}
	if err := worker.SendOffer(ctx, secondRide, driverID); err == nil {
		t.Fatal("unrouted offer and unavailable push reported success")
	}
	secondKey := "offer:delivery:" + secondRide.String() + ":" + driverID.String() + ":1"
	if values, err := rc.GetRaw().HGetAll(ctx, secondKey).Result(); err != nil || values["ws_sent_at"] != "" || values["push_accepted_at"] != "" || values["last_failure"] != "push_failed" {
		t.Fatalf("false delivery telemetry: %v, %v", values, err)
	}
	connB2 := connectDriverEventually(t, apiB, driverID)
	_ = connB2.SetReadDeadline(time.Now().Add(3 * time.Second))
	if err := connB2.ReadJSON(&delivered); err != nil || delivered.Data["ride_id"] != secondRide.String() {
		t.Fatalf("missed offer not recovered: %+v, %v", delivered, err)
	}
	if err := connB2.WriteJSON(map[string]any{"type": "ride.offer.ack", "ride_id": secondRide.String(), "driver_id": driverID.String(), "matching_generation": 2}); err != nil {
		t.Fatal(err)
	}
	if err := connB2.WriteJSON(map[string]any{"type": "ride.offer.ack", "ride_id": secondRide.String(), "driver_id": uuid.NewString(), "matching_generation": 1}); err != nil {
		t.Fatal(err)
	}
	if value, err := rc.GetRaw().HGet(ctx, secondKey, "client_acked_at").Result(); err == nil && value != "" {
		t.Fatal("stale or foreign ACK was recorded")
	}
	if err := connB2.WriteJSON(map[string]any{"type": "ride.offer.ack", "ride_id": secondRide.String(), "driver_id": driverID.String(), "matching_generation": 1}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); ; {
		value, _ := rc.GetRaw().HGet(ctx, secondKey, "client_acked_at").Result()
		if value != "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("valid ACK after reconnect was not recorded")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
