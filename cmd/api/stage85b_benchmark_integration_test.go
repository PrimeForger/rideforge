//go:build integration

package main

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	_ "github.com/lib/pq"
	goredis "github.com/redis/go-redis/v9"
)

type baselineConfig struct {
	Scenario    string `json:"scenario"`
	Seed        int64  `json:"seed"`
	Drivers     int    `json:"drivers"`
	Rides       int    `json:"rides"`
	Markets     int    `json:"markets"`
	RideRateMin int    `json:"ride_rate_per_min"`
	GPSInterval string `json:"gps_interval"`
	Warmup      string `json:"warmup"`
	Duration    string `json:"duration"`
}

type baselineRide struct {
	Index                 int     `json:"index"`
	Market                int     `json:"market"`
	ScheduleSlipMS        float64 `json:"schedule_slip_ms"`
	HTTPMS                float64 `json:"http_ms"`
	OfferMS               float64 `json:"request_to_offer_ms,omitempty"`
	ACKMS                 float64 `json:"request_to_ack_ms,omitempty"`
	AcceptMS              float64 `json:"request_to_accept_ms,omitempty"`
	AuthoritativeAcceptMS float64 `json:"request_to_committed_assignment_ms,omitempty"`
	OfferToACKMS          float64 `json:"offer_receipt_to_ack_write_ms,omitempty"`
	AcceptHTTPMS          float64 `json:"acceptance_http_ms,omitempty"`
	HTTPStatus            int     `json:"http_status"`
	OfferReceived         bool    `json:"offer_received"`
	ACKSent               bool    `json:"ack_sent"`
	Accepted              bool    `json:"accepted"`
	AssignmentVerified    bool    `json:"assignment_verified"`
	Error                 string  `json:"error,omitempty"`
	RideID                string  `json:"ride_id,omitempty"`
	DriverID              string  `json:"driver_id,omitempty"`
	OfferRowCount         int     `json:"offer_row_count"`
	UnauthorizedRows      int     `json:"unauthorized_offer_rows"`
}

type baselineResult struct {
	MeasurementVersion  int                           `json:"measurement_version"`
	SourceRevision      string                        `json:"source_revision,omitempty"`
	GeneratorPID        int                           `json:"generator_pid"`
	DriverSetupMS       float64                       `json:"driver_setup_ms"`
	RequestObservations []baselineObservation         `json:"request_observations"`
	ObservationDrops    int                           `json:"observation_drops"`
	GeneratorBefore     baselineGeneratorRuntime      `json:"generator_before"`
	GeneratorAfter      baselineGeneratorRuntime      `json:"generator_after"`
	Config              baselineConfig                `json:"config"`
	StartedUTC          string                        `json:"started_utc"`
	MeasuredStartUTC    string                        `json:"measured_start_utc"`
	MeasuredEndUTC      string                        `json:"measured_end_utc"`
	EndedUTC            string                        `json:"ended_utc"`
	OfferedRides        int                           `json:"offered_rides"`
	CreatedRides        int                           `json:"created_rides"`
	ReceivedOffers      int                           `json:"received_offers"`
	AcceptedRides       int                           `json:"accepted_rides"`
	GPSAttempts         int64                         `json:"gps_attempts"`
	GPSSuccesses        int64                         `json:"gps_successes"`
	GPSHTTPStatuses     map[string]int64              `json:"gps_http_statuses,omitempty"`
	MetricsBefore       map[string]map[string]float64 `json:"metrics_before"`
	MetricsAfter        map[string]map[string]float64 `json:"metrics_after"`
	Rides               []baselineRide                `json:"rides"`
	Failures            []string                      `json:"failures,omitempty"`
}

type baselineDriver struct {
	gpsMu          sync.Mutex
	currentRide    string
	availableAfter atomic.Int64
	authorized     bool
	id             uuid.UUID
	market         int
	lat            float64
	lng            float64
	ws             *websocket.Conn
	instance       string
	session        string
	token          string
	busy           atomic.Bool
	stage          atomic.Int32
	active         atomic.Bool
	seq            atomic.Int64
}

type baselineOffer struct {
	rideID     string
	driverID   uuid.UUID
	receivedAt time.Time
	ackAt      time.Time
	ackSent    bool
}

func baselineEnvInt(t *testing.T, name string, fallback, min, max int) int {
	t.Helper()
	if os.Getenv(name) == "" {
		return fallback
	}
	n, err := strconv.Atoi(os.Getenv(name))
	if err != nil || n < min || n > max {
		t.Fatalf("%s must be between %d and %d", name, min, max)
	}
	return n
}

func baselineEnvDuration(t *testing.T, name string, fallback time.Duration) time.Duration {
	t.Helper()
	if os.Getenv(name) == "" {
		return fallback
	}
	ceiling := 10 * time.Minute
	if name == "STAGE85B_DURATION" && os.Getenv("STAGE853_LIFECYCLE") == "1" {
		ceiling = 60 * time.Minute
	}
	d, err := time.ParseDuration(os.Getenv(name))
	if err != nil || d < time.Second || d > ceiling {
		t.Fatalf("%s must be a duration from 1s to %s", name, ceiling)
	}
	return d
}

func baselineID(seed int64, kind string, index int) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("rideforge-stage85b/%d/%s/%d", seed, kind, index)))
}

func baselineToken(id uuid.UUID, secret string) string {
	return baselineTokenWithLifetime(id, secret, 15*time.Minute)
}

func baselineTokenWithLifetime(id uuid.UUID, secret string, lifetime time.Duration) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]any{"sub": id.String(), "aud": "rideforge-driver-ws", "exp": time.Now().Add(lifetime).Unix()})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	unsigned := header + "." + payload
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(unsigned))
	return unsigned + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// TestStage85BBaseline is opt-in and must run only against a new disposable Compose project.
// Each driver is consumed at most once; this dispatch-only mode intentionally does not execute ride completion.
func TestStage85BBaseline(t *testing.T) {
	if os.Getenv("STAGE85B_RUN") != "1" {
		t.Skip("set STAGE85B_RUN=1 for a disposable performance baseline")
	}
	if os.Getenv("STAGE85B_DISPOSABLE") != "1" {
		t.Fatal("STAGE85B_DISPOSABLE=1 is required; this benchmark creates durable synthetic rows")
	}
	api1, api2 := os.Getenv("STAGE84_API1_URL"), os.Getenv("STAGE84_API2_URL")
	dsn, redisAddr, secret := os.Getenv("POSTGRES_TEST_DSN"), os.Getenv("REDIS_TEST_ADDR"), os.Getenv("DRIVER_WS_JWT_SECRET")
	if api1 == "" || api2 == "" || dsn == "" || redisAddr == "" || secret == "" {
		t.Fatal("Stage 8.4 API URLs, disposable PostgreSQL/Redis, and JWT secret are required")
	}
	fullLifecycle := os.Getenv("STAGE853_LIFECYCLE") == "1"
	apis := capacityAPIEndpoints(api1, api2, os.Getenv("STAGE853_API3_URL"), os.Getenv("STAGE853_API4_URL"))
	if fullLifecycle && len(apis) != baselineEnvInt(t, "STAGE853_API_COUNT", 2, 1, 4) {
		t.Fatal("API replica endpoints do not match declared count")
	}
	minDrivers := 4
	if fullLifecycle {
		minDrivers = 1
	}
	drivers := baselineEnvInt(t, "STAGE85B_DRIVERS", 20, minDrivers, 1000)
	scenario := os.Getenv("STAGE85B_SCENARIO")
	if scenario == "" {
		scenario = "dense"
	}
	switch scenario {
	case "dense", "sparse", "mixed", "mixed_far", "rank51", "no_supply", "insufficient":
	default:
		t.Fatalf("unsupported STAGE85B_SCENARIO %q", scenario)
	}
	markets := baselineEnvInt(t, "STAGE85B_MARKETS", 2, 1, 2)
	seed := int64(baselineEnvInt(t, "STAGE85B_SEED", 1, 1, math.MaxInt32))
	rate := baselineEnvInt(t, "STAGE85B_RIDE_RATE_MIN", 30, 1, 600)
	duration := baselineEnvDuration(t, "STAGE85B_DURATION", 20*time.Second)
	warmup := baselineEnvDuration(t, "STAGE85B_WARMUP", 3*time.Second)
	gpsInterval := baselineEnvDuration(t, "STAGE85B_GPS_INTERVAL", 5*time.Second)
	minRides := 1
	if fullLifecycle && os.Getenv("STAGE853_KIND") == "gps_only" {
		minRides = 0
	}
	maxRides := 100
	if fullLifecycle {
		maxRides = 5000
	}
	rides := baselineEnvInt(t, "STAGE85B_RIDES", 5, minRides, maxRides)
	if !fullLifecycle && rides > drivers/3 {
		t.Fatalf("rides=%d exceeds one-use driver budget %d; set more drivers", rides, drivers/3)
	}
	interval := time.Minute / time.Duration(rate)
	if time.Duration(rides-1)*interval >= duration {
		t.Fatal("duration is too short to schedule all requested rides at the offered rate")
	}
	cfg := baselineConfig{Scenario: scenario, Seed: seed, Drivers: drivers, Rides: rides, Markets: markets, RideRateMin: rate,
		GPSInterval: gpsInterval.String(), Warmup: warmup.String(), Duration: duration.String()}
	setupStarted := time.Now()
	observations := &baselineObservations{limit: 600000}
	if err := baselinePhase("setup"); err != nil {
		t.Fatal(err)
	}
	// Driver and geography setup is outside the measured window and may be slow on Windows.
	ctx, cancel := context.WithTimeout(context.Background(), 85*time.Minute)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Observation connections have their own budget, independent of application pools.
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(8)
	rdb := goredis.NewClient(&goredis.Options{Addr: redisAddr})
	defer rdb.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}

	// Keep deterministic trial polygons disjoint when successive seeds share a database.
	offset := float64(seed%100) * 0.5
	locations := [2][2]float64{{11.25 + offset, 21.25}, {-11.25 - offset, -21.25}}
	for market := 0; market < markets; market++ {
		lat, lng := locations[market][0], locations[market][1]
		country, region := baselineID(seed, "country", market), baselineID(seed, "region", market)
		area, route := baselineID(seed, "area", market), baselineID(seed, "route", market)
		polygon := fmt.Sprintf("MULTIPOLYGON(((%f %f,%f %f,%f %f,%f %f,%f %f)))",
			lng-.2, lat-.2, lng+.2, lat-.2, lng+.2, lat+.2, lng-.2, lat+.2, lng-.2, lat-.2)
		for _, step := range []struct {
			query string
			args  []any
		}{
			{`INSERT INTO countries (id,code,name) VALUES ($1,$2,$2)`, []any{country, country.String()}},
			{`INSERT INTO administrative_regions (id,country_id,code,name,boundary) VALUES ($1,$2,$3,$3,ST_GeomFromText($4,4326))`, []any{region, country, region.String(), polygon}},
			{`INSERT INTO service_areas (id,name,boundary,status) VALUES ($1,$2,ST_GeomFromText($3,4326),'ACTIVE')`, []any{area, area.String(), polygon}},
			{`INSERT INTO service_area_routes (id,origin_area_id,destination_area_id,active) VALUES ($1,$2,$2,true)`, []any{route, area}},
		} {
			if _, err := db.ExecContext(ctx, step.query, step.args...); err != nil {
				t.Fatal(err)
			}
		}
	}

	clients := make([]*baselineDriver, 0, drivers)
	var clientsMu sync.RWMutex
	offerCh := make(chan baselineOffer, drivers*2)
	var readerWG sync.WaitGroup
	gpsCtx, stopGPS := context.WithCancel(ctx)
	var gpsWG sync.WaitGroup
	gpsWG.Add(1)
	go func() {
		defer gpsWG.Done()
		if fullLifecycle {
			return
		}
		ticker := time.NewTicker(gpsInterval)
		defer ticker.Stop()
		for {
			select {
			case <-gpsCtx.Done():
				return
			case scheduled := <-ticker.C:
				clientsMu.RLock()
				snapshot := append([]*baselineDriver(nil), clients...)
				clientsMu.RUnlock()
				var wg sync.WaitGroup
				for _, c := range snapshot {
					if !c.active.Load() {
						continue
					}
					wg.Add(1)
					go func(c *baselineDriver) {
						defer wg.Done()
						lat, lng := c.lat, c.lng
						// Stop scheduling separately; started calls drain with bounded I/O.
						baselineMeasuredPost(ctx, observations, "gps", api1+"/driver/location", map[string]any{
							"driver_id": c.id, "lat": lat, "lng": lng, "accuracy": 5, "speed": 0, "bearing": 0,
							"seq": c.seq.Add(1), "instance_id": c.instance, "session_id": c.session,
						}, c.token, scheduled)
					}(c)
				}
				wg.Wait()
			}
		}
	}()
	defer func() { stopGPS(); gpsWG.Wait() }()
	workloadCtx := ctx
	setupOne := func(ctx context.Context, i int) error {
		market := i % markets
		id := baselineID(seed, "driver", i)
		if _, err := db.ExecContext(ctx, `INSERT INTO drivers (id,status,status_revision) VALUES ($1,'OFFLINE',0)`, id); err != nil {
			return err
		}
		lat, lng := locations[market][0], locations[market][1]
		lat, lng = capacityFixturePoint(lat, lng, i/markets, fullLifecycle && os.Getenv("STAGE853_DISTRIBUTED") == "1")
		authorized := scenario != "no_supply" && !(scenario == "mixed" && (i/markets)%4 == 0) && (scenario != "insufficient" || i/markets == 0)
		if scenario == "mixed_far" {
			authorized = (i/markets)%4 != 0
		}
		if scenario == "rank51" {
			authorized = i/markets >= 50
		}
		if authorized {
			if _, err := db.ExecContext(ctx, `INSERT INTO driver_region_authorizations (driver_id,administrative_region_id,active) VALUES ($1,$2,true)`, id, baselineID(seed, "region", market)); err != nil {
				return err
			}
		}
		if scenario == "mixed" && authorized {
			lat += 0.003
		}
		if scenario == "mixed_far" && authorized {
			lat += 0.0117
		}
		if scenario == "rank51" && authorized {
			lat += 0.001
		}
		if scenario == "sparse" {
			lat += float64((i/markets)%5-2) * 0.006
			lng += float64((i/markets)%3-1) * 0.006
		}
		onlineStarted := time.Now()
		if status, body := baselineMeasuredPost(ctx, observations, "online", api1+"/driver/online", map[string]any{"driver_id": id, "lat": lat, "lng": lng}, "", time.Time{}); status != http.StatusAccepted {
			return fmt.Errorf("driver %d online: %d %s", i, status, body)
		}
		client := &baselineDriver{id: id, market: market, lat: lat, lng: lng, token: baselineToken(id, secret), authorized: authorized}
		if fullLifecycle {
			client.token = baselineTokenWithLifetime(id, secret, 90*time.Minute)
		}
		if err := stage84Eventually(ctx, func() (bool, error) {
			state, err := rdb.HGet(ctx, "driver:"+id.String(), "status").Result()
			return state == "ONLINE", err
		}); err != nil {
			return fmt.Errorf("driver %d ONLINE projection: %v", i, err)
		}
		observations.record("online_projection", onlineStarted, time.Now(), http.StatusAccepted, 0, "")
		api := apis[i%len(apis)]
		wsStarted := time.Now()
		handshakeCtx, handshakeCancel := context.WithTimeout(ctx, 5*time.Second)
		ws, _, err := websocket.DefaultDialer.DialContext(handshakeCtx, "ws"+strings.TrimPrefix(api, "http")+"/ws/driver", http.Header{"Authorization": []string{"Bearer " + client.token}})
		handshakeCancel()
		if err != nil {
			return fmt.Errorf("driver %d WebSocket: %v", i, err)
		}
		observations.record("websocket_connect", wsStarted, time.Now(), http.StatusSwitchingProtocols, 0, "")
		client.ws = ws
		setupOK := false
		defer func() {
			if !setupOK {
				_ = ws.Close()
			}
		}()

		_ = ws.SetReadDeadline(time.Now().Add(85 * time.Minute))
		var welcome struct {
			Type string            `json:"type"`
			Data map[string]string `json:"data"`
		}
		if err := ws.ReadJSON(&welcome); err != nil || welcome.Type != "driver.location.session" {
			return fmt.Errorf("driver %d welcome: %v %+v", i, err, welcome)
		}
		observations.record("websocket_session", wsStarted, time.Now(), http.StatusSwitchingProtocols, 0, "")
		client.instance, client.session = welcome.Data["instance_id"], welcome.Data["session_id"]
		if status, body := baselineMeasuredPost(ctx, observations, "initial_gps", api1+"/driver/location", map[string]any{
			"driver_id": client.id, "lat": lat, "lng": lng, "accuracy": 5, "speed": 0, "bearing": 0,
			"seq": client.seq.Add(1), "instance_id": client.instance, "session_id": client.session,
		}, client.token, time.Time{}); status != http.StatusAccepted {
			return fmt.Errorf("driver %d initial GPS: %d %s", i, status, body)
		}
		client.active.Store(true)
		readerWG.Add(1)
		go func(c *baselineDriver) {
			defer readerWG.Done()
			if fullLifecycle {
				defer c.active.Store(false)
			}
			for workloadCtx.Err() == nil {
				var message struct {
					Type string            `json:"type"`
					Data map[string]string `json:"data"`
				}
				if err := c.ws.ReadJSON(&message); err != nil {
					return
				}
				if message.Type != "ride.offer.received" {
					continue
				}
				generation, _ := strconv.Atoi(message.Data["matching_generation"])
				receivedAt := time.Now()
				ackErr := c.ws.WriteJSON(map[string]any{"type": "ride.offer.ack", "ride_id": message.Data["ride_id"],
					"driver_id": c.id.String(), "matching_generation": generation})
				select {
				case offerCh <- baselineOffer{message.Data["ride_id"], c.id, receivedAt, time.Now(), ackErr == nil}:
				case <-workloadCtx.Done():
					return
				}
			}
		}(client)
		client.active.Store(true)
		clientsMu.Lock()
		clients = append(clients, client)
		clientsMu.Unlock()
		setupOK = true
		return nil
	}
	setupWorkers := 1
	if fullLifecycle {
		setupWorkers = baselineEnvInt(t, "STAGE853_SETUP_WORKERS", 8, 1, 32)
	}
	setupCtx, setupCancel := context.WithTimeout(ctx, 2*time.Minute)
	defer setupCancel()
	if err := runBoundedSetup(setupCtx, drivers, setupWorkers, setupOne); err != nil {
		for _, c := range clients {
			_ = c.ws.Close()
		}
		readerWG.Wait()
		t.Fatal(err)
	}
	if fullLifecycle {
		sort.Slice(clients, func(i, j int) bool { return clients[i].id.String() < clients[j].id.String() })
	}
	defer func() {
		for _, c := range clients {
			_ = c.ws.Close()
		}
		readerWG.Wait()
	}()
	if err := stage84Eventually(ctx, func() (bool, error) {
		for _, c := range clients {
			if rdb.Get(ctx, "driver:h3_cell:"+c.id.String()).Val() == "" {
				return false, nil
			}
			state, err := rdb.HGet(ctx, "driver:"+c.id.String(), "status").Result()
			if err != nil || state != "ONLINE" {
				return false, err
			}
		}
		var pending int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM outbox_events WHERE published=false`).Scan(&pending); err != nil {
			return false, err
		}
		return pending == 0, nil
	}); err != nil {
		t.Fatalf("supply readiness and outbox drain: %v", err)
	}

	if fullLifecycle {
		runLifecycleWorkload(t, ctx, db, rdb, clients, offerCh, observations, cfg, locations, setupStarted)
		return
	}

	result := baselineResult{MeasurementVersion: 2, SourceRevision: os.Getenv("STAGE85B_SOURCE_REVISION"), GeneratorPID: os.Getpid(), DriverSetupMS: float64(time.Since(setupStarted)) / float64(time.Millisecond), Config: cfg, StartedUTC: time.Now().UTC().Format(time.RFC3339Nano),
		Rides: make([]baselineRide, rides)}
	endpoints := map[string]string{"api1": api1, "api2": api2,
		"worker1": os.Getenv("STAGE85B_WORKER1_URL"), "worker2": os.Getenv("STAGE85B_WORKER2_URL")}
	if err := baselinePhase("warmup"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-time.After(warmup):
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	result.MetricsBefore = baselineScrape(ctx, endpoints)
	// Optional test-only barrier lets fault scenarios interrupt a dependency after
	// supply is ready, without changing the normal performance workload.
	if ready := os.Getenv("STAGE85B_READY_FILE"); ready != "" {
		release := os.Getenv("STAGE85B_RELEASE_FILE")
		if release == "" {
			t.Fatal("STAGE85B_RELEASE_FILE is required with STAGE85B_READY_FILE")
		}
		if err := os.WriteFile(ready, []byte("ready\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := stage84Eventually(ctx, func() (bool, error) {
			_, err := os.Stat(release)
			if os.IsNotExist(err) {
				return false, nil
			}
			return err == nil, err
		}); err != nil {
			t.Fatal(err)
		}
	}
	runDeadline := time.Now().Add(duration + 40*time.Second)

	start := time.Now()
	result.MeasuredStartUTC = start.UTC().Format(time.RFC3339Nano)
	result.GeneratorBefore = baselineRuntime()
	if err := baselinePhase("measuring"); err != nil {
		t.Fatal(err)
	}
	var ridesWG sync.WaitGroup
	var mu sync.Mutex
	startByRide := make(map[string]time.Time, rides)
	indexByRide := make(map[string]int, rides)
	for i := 0; i < rides; i++ {
		result.Rides[i] = baselineRide{Index: i, Market: i % markets}
		ridesWG.Add(1)
		go func(i int) {
			defer ridesWG.Done()
			scheduled := start.Add(time.Duration(i) * interval)
			select {
			case <-time.After(time.Until(scheduled)):
			case <-ctx.Done():
				return
			}
			began := time.Now()
			market := i % markets
			lat, lng := locations[market][0], locations[market][1]
			status, body := stage84PostJSON(ctx, []string{api1, api2}[i%2]+"/rides", map[string]any{
				"rider_id": baselineID(seed, "rider", i), "pickup_latitude": lat, "pickup_longitude": lng,
				"destination_latitude": lat, "destination_longitude": lng,
			}, "")
			item := baselineRide{Index: i, Market: market, HTTPStatus: status,
				ScheduleSlipMS: math.Max(0, float64(began.Sub(scheduled).Microseconds())/1000),
				HTTPMS:         float64(time.Since(began).Microseconds()) / 1000}
			if status == http.StatusCreated {
				var created struct {
					RideID string `json:"ride_id"`
				}
				if err := json.Unmarshal(body, &created); err == nil && created.RideID != "" {
					item.RideID = created.RideID
				} else {
					item.Error = "invalid creation response"
				}
			} else {
				item.Error = fmt.Sprintf("ride creation status %d: %s", status, strings.TrimSpace(string(body)))
			}
			mu.Lock()
			result.Rides[i] = item
			if item.RideID != "" {
				startByRide[item.RideID] = began
				indexByRide[item.RideID] = i
			}
			mu.Unlock()
		}(i)
	}
	ridesDone := make(chan struct{})
	go func() { ridesWG.Wait(); close(ridesDone) }()
	accepted := make(map[string]bool, rides)
	deadline := time.NewTimer(time.Until(runDeadline))
	defer deadline.Stop()
	for len(accepted) < rides && ctx.Err() == nil && time.Now().Before(runDeadline) {
		select {
		case offer := <-offerCh:
			mu.Lock()
			began, known := startByRide[offer.rideID]
			index := indexByRide[offer.rideID]
			mu.Unlock()
			if !known || accepted[offer.rideID] {
				continue
			}
			accepted[offer.rideID] = true
			mu.Lock()
			item := &result.Rides[index]
			item.OfferReceived = true
			item.ACKSent = offer.ackSent
			item.DriverID = offer.driverID.String()
			item.OfferMS = float64(offer.receivedAt.Sub(began).Microseconds()) / 1000
			item.ACKMS = float64(offer.ackAt.Sub(began).Microseconds()) / 1000
			item.OfferToACKMS = float64(offer.ackAt.Sub(offer.receivedAt)) / float64(time.Millisecond)
			mu.Unlock()
			acceptStarted := time.Now()
			status, _ := baselineMeasuredPost(ctx, observations, "acceptance", api1+"/driver/rides/accept", map[string]any{
				"ride_id": offer.rideID, "driver_id": offer.driverID.String()}, stage84ScopedToken(offer.driverID, secret, "rideforge-driver-lifecycle"), time.Time{})
			mu.Lock()
			item.AcceptHTTPMS = float64(time.Since(acceptStarted)) / float64(time.Millisecond)
			if status == http.StatusAccepted {
				item.AcceptMS = float64(time.Since(began).Microseconds()) / 1000
				for _, c := range clients {
					if c.id == offer.driverID {
						c.active.Store(false)
						break
					}
				}
				mu.Unlock()
				authorityCtx, done := context.WithTimeout(ctx, 20*time.Second)
				authorityErr := stage84Eventually(authorityCtx, func() (bool, error) {
					var assigned sql.NullString
					var state string
					err := db.QueryRowContext(authorityCtx, `SELECT driver_id,status FROM rides WHERE id=$1`, offer.rideID).Scan(&assigned, &state)
					return assigned.Valid && assigned.String == offer.driverID.String() && state == "ACCEPTED", err
				})
				done()
				mu.Lock()
				if authorityErr == nil {
					item.Accepted = true
					item.AuthoritativeAcceptMS = float64(time.Since(began).Microseconds()) / 1000
				} else {
					item.Error = "committed assignment not observed within 20s"
				}
			} else {
				item.Error = fmt.Sprintf("accept status %d", status)
			}
			mu.Unlock()
		case <-ctx.Done():
		case <-deadline.C:
			goto offersDone
		}
	}
offersDone:
	<-ridesDone
	result.OfferedRides = rides
	for _, item := range result.Rides {
		if item.RideID != "" {
			result.CreatedRides++
		}
	}
	if remaining := time.Until(start.Add(duration)); remaining > 0 {
		select {
		case <-time.After(remaining):
		case <-ctx.Done():
		}
	}
	measuredEnd := time.Now()
	if err := baselinePhase("draining"); err != nil {
		t.Fatal(err)
	}
	stopGPS()
	gpsWG.Wait()
	result.MeasuredEndUTC = measuredEnd.UTC().Format(time.RFC3339Nano)
	result.GPSHTTPStatuses = map[string]int64{}
	for _, sample := range observations.window("gps", start, measuredEnd) {
		result.GPSAttempts++
		result.GPSHTTPStatuses[strconv.Itoa(sample.HTTPStatus)]++
		if sample.HTTPStatus == http.StatusAccepted {
			result.GPSSuccesses++
		}
	}
	result.RequestObservations, result.ObservationDrops = observations.snapshot()
	result.GeneratorAfter = baselineRuntime()
	verifyCtx, verifyDone := context.WithTimeout(ctx, 10*time.Second)
	defer verifyDone()
	for i := range result.Rides {
		item := &result.Rides[i]
		if item.RideID == "" {
			continue
		}
		if !item.OfferReceived && item.Error == "" {
			if scenario == "no_supply" {
				item.Error = "no eligible supply; no offer within observation window"
			} else {
				item.Error = "offer censored by benchmark deadline"
			}
		}
		if err := db.QueryRowContext(verifyCtx, `SELECT count(*), count(*) FILTER (WHERE d.driver_id IS NULL)
			FROM ride_driver_offers o LEFT JOIN driver_region_authorizations d
			ON d.driver_id=o.driver_id AND d.administrative_region_id=$2 AND d.active
			WHERE o.ride_id=$1`, item.RideID, baselineID(seed, "region", item.Market)).Scan(&item.OfferRowCount, &item.UnauthorizedRows); err != nil {
			item.Error = "offer verification query failed"
		}
		if item.Accepted {
			var assigned sql.NullString
			var status string
			if err := db.QueryRowContext(verifyCtx, `SELECT driver_id,status FROM rides WHERE id=$1`, item.RideID).Scan(&assigned, &status); err != nil {
				item.Error = "assignment verification query failed"
			} else {
				item.AssignmentVerified = assigned.Valid && assigned.String == item.DriverID && status == "ACCEPTED"
			}
		}
		if item.OfferReceived {
			result.ReceivedOffers++
		}
		if item.Accepted {
			result.AcceptedRides++
		}
	}
	scrapeCtx, scrapeDone := context.WithTimeout(ctx, 10*time.Second)
	result.MetricsAfter = baselineScrape(scrapeCtx, endpoints)
	scrapeDone()
	result.EndedUTC = time.Now().UTC().Format(time.RFC3339Nano)
	if err := baselinePhase("done"); err != nil {
		t.Fatal(err)
	}
	if result.ObservationDrops > 0 {
		result.Failures = append(result.Failures, "benchmark observation limit exceeded")
	}
	encoded, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("STAGE85B_RESULT_FILE"); path != "" {
		if err := os.WriteFile(path, append(encoded, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("baseline: rides=%d created=%d offers=%d accepted=%d GPS=%d/%d", rides, result.CreatedRides,
		result.ReceivedOffers, result.AcceptedRides, result.GPSSuccesses, result.GPSAttempts)
	if result.ObservationDrops > 0 {
		t.Fatal("benchmark observation capacity exhausted; measurement invalid")
	}
	if scenario == "insufficient" {
		if markets != 1 || rides != 2 || result.CreatedRides != 2 || result.ReceivedOffers != 1 || result.AcceptedRides != 1 {
			t.Fatalf("insufficient-supply outcome counts: created=%d offered=%d accepted=%d", result.CreatedRides, result.ReceivedOffers, result.AcceptedRides)
		}
		for _, item := range result.Rides {
			if item.UnauthorizedRows != 0 {
				t.Fatal("unauthorized offer")
			}
			if item.Accepted {
				if !item.AssignmentVerified {
					t.Fatal("assignment not authoritative")
				}
				continue
			}
			var state string
			if err := db.QueryRowContext(verifyCtx, `SELECT status FROM rides WHERE id=$1`, item.RideID).Scan(&state); err != nil {
				t.Fatal(err)
			}
			if state != "MATCHING_FAILED" || item.OfferRowCount != 0 {
				t.Fatalf("unsuccessful ride stranded: %s offers=%d", state, item.OfferRowCount)
			}
		}
		return
	}
	if result.CreatedRides != rides || result.ReceivedOffers != rides || result.AcceptedRides != rides {
		if scenario == "no_supply" && result.CreatedRides == rides && result.ReceivedOffers == 0 && result.AcceptedRides == 0 {
			checkCtx, done := context.WithTimeout(ctx, 5*time.Second)
			defer done()
			for _, item := range result.Rides {
				if item.OfferRowCount != 0 || item.UnauthorizedRows != 0 {
					t.Fatalf("no-supply offer row: %+v", item)
				}
				var assigned sql.NullString
				var state string
				var matchingPublished int
				if err := db.QueryRowContext(checkCtx, `SELECT driver_id,status FROM rides WHERE id=$1`, item.RideID).Scan(&assigned, &state); err != nil {
					t.Fatal(err)
				}
				if err := db.QueryRowContext(checkCtx, `SELECT count(*) FROM outbox_events WHERE aggregate_id=$1 AND event_type='matching.started' AND published`, item.RideID).Scan(&matchingPublished); err != nil {
					t.Fatal(err)
				}
				if assigned.Valid || state != "MATCHING_FAILED" || matchingPublished == 0 {
					t.Fatalf("no-supply ride not safely processed: state=%s assigned=%v matching_published=%d", state, assigned.Valid, matchingPublished)
				}
				if err := stage84Eventually(checkCtx, func() (bool, error) {
					active, err := rdb.HGet(checkCtx, "demand:ride:"+item.RideID, "active").Result()
					return active == "0", err
				}); err != nil {
					t.Fatalf("terminal demand was not removed: %v", err)
				}
			}
			return
		}
		t.Fatalf("incomplete benchmark: created=%d/%d offered=%d/%d accepted=%d/%d; inspect %s",
			result.CreatedRides, rides, result.ReceivedOffers, rides, result.AcceptedRides, rides, os.Getenv("STAGE85B_RESULT_FILE"))
	}
	for _, item := range result.Rides {
		if item.UnauthorizedRows != 0 || item.OfferRowCount == 0 || !item.ACKSent || !item.AssignmentVerified {
			t.Fatalf("ride %d correctness failure: %+v", item.Index, item)
		}
	}
}

func baselineScrape(ctx context.Context, endpoints map[string]string) map[string]map[string]float64 {
	result := make(map[string]map[string]float64)
	for role, url := range endpoints {
		if url == "" {
			continue
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/metrics", nil)
		if err != nil {
			continue
		}
		response, err := http.DefaultClient.Do(req)
		if err != nil {
			continue
		}
		values := make(map[string]float64)
		reader := bufio.NewScanner(io.LimitReader(response.Body, 2<<20))
		for reader.Scan() {
			line := reader.Text()
			if strings.HasPrefix(line, "#") || !strings.Contains(line, " ") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) != 2 {
				continue
			}
			name := fields[0]
			metric := strings.SplitN(name, "{", 2)[0]
			if metric != "process_start_time_seconds" && !strings.HasPrefix(metric, "discovery_") && !strings.HasPrefix(metric, "kafka_") && !strings.HasPrefix(metric, "matching_business_") && !strings.HasPrefix(metric, "matching_attempts_") && !strings.HasPrefix(metric, "driver_offers_") && !strings.HasPrefix(metric, "ride_creation_") && !strings.HasPrefix(metric, "postgres_pool_") &&
				!strings.HasPrefix(metric, "driver_location_") && !strings.HasPrefix(metric, "offer_expiration_") &&
				!strings.HasPrefix(metric, "heartbeat_recovery_") && !strings.HasPrefix(metric, "projection_recovery_") &&
				!strings.HasPrefix(metric, "demand_reconciliation_") && !strings.HasPrefix(metric, "h3_") &&
				!strings.HasPrefix(metric, "postgres_transaction_") && !strings.HasPrefix(metric, "event_transaction_") &&
				!strings.HasPrefix(metric, "outbox_") && !strings.HasPrefix(metric, "kafka_handler_") &&
				!strings.HasPrefix(metric, "matching_duration_") && !strings.HasPrefix(metric, "dispatch_") &&
				!strings.HasPrefix(metric, "websocket_offer_") && !strings.HasPrefix(metric, "authorization_filter_") &&
				!strings.HasPrefix(metric, "geography_resolution_") && !strings.HasPrefix(metric, "offer_persistence_") {
				continue
			}
			if metric != "process_start_time_seconds" && !strings.HasSuffix(metric, "_sum") && !strings.HasSuffix(metric, "_count") && !strings.HasSuffix(metric, "_bucket") && !strings.HasSuffix(metric, "_total") && !strings.HasPrefix(metric, "postgres_pool_") &&
				!strings.HasPrefix(metric, "outbox_pending") && !strings.HasPrefix(metric, "outbox_eligible") && !strings.HasPrefix(metric, "outbox_oldest_") {
				continue
			}
			if value, err := strconv.ParseFloat(fields[1], 64); err == nil {
				values[name] = value
			}
		}
		_ = response.Body.Close()
		result[role] = values
	}
	return result
}
