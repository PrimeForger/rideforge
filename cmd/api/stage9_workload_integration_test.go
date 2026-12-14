//go:build integration

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	firebaseadapter "github.com/ashadashraf/ride-hail-app/internal/infrastructure/firebase"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/testsupport/firebasefixture"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	goredis "github.com/redis/go-redis/v9"
)

func stage9MemoryGuard() error {
	path := os.Getenv("STAGE9_HOST_MEMORY_FILE")
	if path == "" {
		return fmt.Errorf("host memory guard evidence required")
	}
	var sample struct {
		Available      uint64  `json:"memory_available_bytes"`
		At             float64 `json:"sampled_unix"`
		DiskFree       uint64  `json:"host_disk_free_bytes"`
		ResourcesValid bool    `json:"resource_evidence_valid"`
		OOM            bool    `json:"container_oom_killed"`
		SwapPressure   bool    `json:"sustained_swap_pressure"`
	}
	for attempt := 0; attempt < 3; attempt++ {
		data, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("host memory evidence unavailable")
		}
		if json.Unmarshal(data, &sample) == nil {
			break
		}
		if attempt == 2 {
			return fmt.Errorf("host memory evidence corrupt")
		}
		time.Sleep(10 * time.Millisecond)
	}
	age := time.Since(time.Unix(int64(sample.At), 0))
	if age > 10*time.Second || age < -2*time.Second {
		return fmt.Errorf("host memory evidence stale")
	}
	if sample.Available < 1<<30 {
		return fmt.Errorf("host available memory below 1 GiB reserve: %d bytes", sample.Available)
	}
	if !sample.ResourcesValid || sample.OOM || sample.SwapPressure {
		return fmt.Errorf("resource evidence unavailable or OOM/sustained swap pressure")
	}
	if sample.DiskFree < 5<<30 {
		return fmt.Errorf("host disk below 5 GiB reserve")
	}
	return nil
}

// Cancel blocked setup/offer/lifecycle I/O as well as between-request loops.
// The caller waits for completion so callbacks cannot outlive the test.
func stage9GuardWork(ctx context.Context, cancel context.CancelFunc, failed func(error)) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := stage9MemoryGuard(); err != nil {
					failed(err)
					cancel()
					return
				}
			}
		}
	}()
	return done
}

type stage9LoadDriver struct {
	id                uuid.UUID
	token             string
	ws                *websocket.Conn
	session, instance string
	sequence          atomic.Int64
	mu                sync.Mutex
}
type stage9LoadOffer struct {
	ride       string
	driver     *stage9LoadDriver
	generation int
	received   time.Time
}

func stage9Percentile(samples []float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	sort.Float64s(samples)
	return samples[(len(samples)-1)*95/100]
}

// This is an emulator-authenticated bounded screen, not a managed-token benchmark or endurance certification.
func TestStage9AuthenticatedWorkload(t *testing.T) {
	if os.Getenv("RIDEFORGE_REQUIRE_STAGE9_WORKLOAD") != "1" {
		t.Skip("guarded Stage 9 workload not requested")
	}
	n, err := strconv.Atoi(os.Getenv("STAGE9_DRIVERS"))
	if err != nil || (n != 100 && n != 500) {
		t.Fatal("STAGE9_DRIVERS must be 100 or 500")
	}
	if err := stage9MemoryGuard(); err != nil {
		t.Fatal(err)
	}
	screenStarted := time.Now()
	duration := 60 * time.Second
	if value := os.Getenv("STAGE9_DURATION"); value != "" {
		duration, err = time.ParseDuration(value)
		if err != nil || duration < 30*time.Second || duration > 5*time.Minute {
			t.Fatal("invalid bounded workload duration")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), duration+20*time.Minute)
	defer cancel()
	guardDone := stage9GuardWork(ctx, cancel, func(err error) { t.Errorf("resource guard halted workload: %v", err) })
	defer func() { cancel(); <-guardDone }()
	apis := []string{os.Getenv("STAGE9_API1_URL"), os.Getenv("STAGE9_API2_URL")}
	if apis[0] == "" || apis[1] == "" {
		t.Fatal("two Stage 9 APIs required")
	}
	db, err := sql.Open("postgres", os.Getenv("POSTGRES_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(8)
	rdb := goredis.NewClient(&goredis.Options{Addr: os.Getenv("REDIS_TEST_ADDR")})
	defer rdb.Close()
	verifier, _, err := firebaseadapter.New(ctx, "demo-rideforge-stage9")
	if err != nil {
		t.Fatal(err)
	}
	repository := postgres.NewIdentityRepository(db)
	nonce := time.Now().UnixNano() % 1000000000000
	fixture := func(index int) (string, uuid.UUID, uuid.UUID, error) {
		credentials, err := firebasefixture.PhoneIdentity(ctx, os.Getenv("FIREBASE_AUTH_EMULATOR_HOST"), "demo-rideforge-stage9", nonce+int64(index))
		if err != nil {
			return "", uuid.Nil, uuid.Nil, err
		}
		verified, err := verifier.VerifyCurrent(ctx, credentials.Token)
		if err != nil {
			return "", uuid.Nil, uuid.Nil, err
		}
		p, err := repository.Bootstrap(ctx, verified)
		return credentials.Token, p.AccountID, p.RiderID, err
	}
	riderToken, _, _, err := fixture(n + 1)
	if err != nil {
		t.Fatal(err)
	}
	country, region, area, route := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	boundary := `MULTIPOLYGON(((78.3 17.2,78.7 17.2,78.7 17.6,78.3 17.6,78.3 17.2)))`
	for _, step := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO countries(id,code,name) VALUES($1,$2,$2)`, []any{country, country.String()}},
		{`INSERT INTO administrative_regions(id,country_id,code,name,boundary) VALUES($1,$2,$3,$3,ST_Multi(ST_GeomFromText($4,4326)))`, []any{region, country, region.String(), boundary}},
		{`INSERT INTO service_areas(id,name,boundary,status) VALUES($1,$2,ST_Multi(ST_GeomFromText($3,4326)),'ACTIVE')`, []any{area, area.String(), boundary}},
		{`INSERT INTO service_area_routes(id,origin_area_id,destination_area_id,active) VALUES($1,$2,$2,true)`, []any{route, area}},
	} {
		if _, err := db.ExecContext(ctx, step.q, step.args...); err != nil {
			t.Fatal(err)
		}
	}
	drivers := make([]*stage9LoadDriver, n)
	offers := make(chan stage9LoadOffer, n*4)
	var readers sync.WaitGroup
	lastRampGPS := time.Now()
	for i := 0; i < n; i++ {
		if i%10 == 0 {
			if err := stage9MemoryGuard(); err != nil {
				t.Fatal(err)
			}
			if time.Since(lastRampGPS) >= 5*time.Second {
				if err := stage9RampGPS(ctx, apis, drivers[:i]); err != nil {
					t.Fatal("ramp GPS", err)
				}
				lastRampGPS = time.Now()
			}
		}
		token, account, _, err := fixture(i)
		if err != nil {
			t.Fatal("emulator fixture", err)
		}
		d := &stage9LoadDriver{id: uuid.New(), token: token}
		if _, err := db.ExecContext(ctx, `INSERT INTO drivers(id,account_id,approval_status,status) VALUES($1,$2,'APPROVED','OFFLINE')`, d.id, account); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO driver_region_authorizations(driver_id,administrative_region_id,active) VALUES($1,$2,true)`, d.id, region); err != nil {
			t.Fatal(err)
		}
		if status, _ := stage84PostJSON(ctx, apis[i%2]+"/driver/online", map[string]any{"lat": 17.385, "lng": 78.4867}, token); status != 202 {
			t.Fatalf("driver online status=%d", status)
		}
		if err := stage84Eventually(ctx, func() (bool, error) {
			value, err := rdb.HGet(ctx, "driver:"+d.id.String(), "status").Result()
			return value == "ONLINE", err
		}); err != nil {
			t.Fatal("online projection", err)
		}
		ws, response, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(apis[i%2], "http")+"/ws/driver", http.Header{"Authorization": []string{"Bearer " + token}})
		if err != nil {
			status := 0
			if response != nil {
				status = response.StatusCode
				response.Body.Close()
			}
			_, currentErr := verifier.VerifyCurrent(ctx, token)
			t.Fatalf("authenticated socket index=%d status=%d current_verification=%v: %v", i, status, currentErr, err)
		}
		d.ws = ws
		drivers[i] = d
		_ = ws.SetReadDeadline(time.Now().Add(10 * time.Second))
		var welcome struct {
			Type string
			Data map[string]string
		}
		if err := ws.ReadJSON(&welcome); err != nil {
			t.Fatal(err)
		}
		d.session, d.instance = welcome.Data["session_id"], welcome.Data["instance_id"]
		if status, _ := stage84PostJSON(ctx, apis[i%2]+"/driver/location", map[string]any{"lat": 17.385, "lng": 78.4867, "accuracy": 5, "seq": d.sequence.Add(1), "session_id": d.session, "instance_id": d.instance}, token); status != 202 {
			t.Fatalf("initial GPS %d", status)
		}
		_ = ws.SetReadDeadline(time.Time{})
		readers.Add(1)
		go func(d *stage9LoadDriver) {
			defer readers.Done()
			for {
				var message struct {
					Type string
					Data map[string]string
				}
				if err := d.ws.ReadJSON(&message); err != nil {
					return
				}
				if message.Type == "ride.offer.received" {
					g, _ := strconv.Atoi(message.Data["matching_generation"])
					select {
					case offers <- stage9LoadOffer{message.Data["ride_id"], d, g, time.Now()}:
					case <-ctx.Done():
						return
					}
				}
			}
		}(d)
	}
	if err := stage9RampGPS(ctx, apis, drivers); err != nil {
		t.Fatal("final ramp GPS", err)
	}
	defer func() {
		cancel()
		for _, d := range drivers {
			if d != nil && d.ws != nil {
				_ = d.ws.Close()
			}
		}
		readers.Wait()
	}()
	measured := time.Now()
	end := measured.Add(duration)
	var gpsMu sync.Mutex
	var gpsLatency, createLatency, offerLatency, lifecycleLatency []float64
	var gpsFailures atomic.Int64
	var gpsAttempts atomic.Int64
	workCtx, stopWork := context.WithCancel(ctx)
	defer stopWork()
	var gps sync.WaitGroup
	// Sixteen bounded senders preserve a five-second cadence without one provider query per packet.
	for worker := 0; worker < 16; worker++ {
		gps.Add(1)
		go func(worker int) {
			defer gps.Done()
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-workCtx.Done():
					return
				case <-ticker.C:
					for i := worker; i < n; i += 16 {
						d := drivers[i]
						started := time.Now()
						status, _ := stage84PostJSON(workCtx, apis[i%2]+"/driver/location", map[string]any{"lat": 17.385, "lng": 78.4867, "accuracy": 5, "seq": d.sequence.Add(1), "session_id": d.session, "instance_id": d.instance}, d.token)
						gpsAttempts.Add(1)
						if status != 202 {
							gpsFailures.Add(1)
						}
						gpsMu.Lock()
						gpsLatency = append(gpsLatency, time.Since(started).Seconds()*1000)
						gpsMu.Unlock()
					}
				}
			}
		}(worker)
	}
	completed := 0
	for time.Now().Before(end) {
		if err := stage9MemoryGuard(); err != nil {
			stopWork()
			gps.Wait()
			t.Fatal(err)
		}
		started := time.Now()
		status, body := stage84PostJSON(ctx, apis[completed%2]+"/rides", map[string]any{"pickup_latitude": 17.385, "pickup_longitude": 78.4867, "destination_latitude": 17.39, "destination_longitude": 78.49}, riderToken)
		if status != 201 {
			t.Fatalf("authenticated ride creation %d", status)
		}
		createLatency = append(createLatency, time.Since(started).Seconds()*1000)
		var created struct {
			RideID string `json:"ride_id"`
		}
		_ = json.Unmarshal(body, &created)
		var winner stage9LoadOffer
		timeout := time.NewTimer(10 * time.Second)
	waitOffer:
		for {
			select {
			case candidate := <-offers:
				if candidate.ride == created.RideID {
					winner = candidate
					break waitOffer
				}
			case <-timeout.C:
				t.Fatal("offer deadline exceeded")
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
		timeout.Stop()
		offerLatency = append(offerLatency, winner.received.Sub(started).Seconds()*1000)
		winner.driver.mu.Lock()
		err := winner.driver.ws.WriteJSON(map[string]any{"type": "ride.offer.ack", "ride_id": created.RideID, "matching_generation": winner.generation})
		winner.driver.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		lifecycleStart := time.Now()
		if status, _ := stage84PostJSON(ctx, apis[1]+"/driver/rides/accept", map[string]any{"ride_id": created.RideID}, winner.driver.token); status != 202 {
			t.Fatalf("offer response %d", status)
		}
		if err := stage84Eventually(ctx, func() (bool, error) {
			var status string
			err := db.QueryRowContext(ctx, `SELECT status FROM rides WHERE id=$1`, created.RideID).Scan(&status)
			return status == "ACCEPTED", err
		}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second) // Preserve BUSY time across GPS ticks.
		for _, path := range []string{"arrive", "start", "complete"} {
			if status, _ := stage84PostJSON(ctx, apis[completed%2]+"/driver/rides/"+path, map[string]any{"ride_id": created.RideID}, winner.driver.token); status != 200 {
				t.Fatalf("lifecycle %s: %d", path, status)
			}
		}
		lifecycleLatency = append(lifecycleLatency, time.Since(lifecycleStart).Seconds()*1000)
		completed++
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	stopWork()
	gps.Wait()
	measuredDuration := time.Since(measured)
	if err := stage9MemoryGuard(); err != nil {
		t.Fatal(err)
	}
	reconnected, reconnectP95, err := stage9ExpiryReconnect(ctx, apis, drivers)
	if err != nil {
		t.Fatal("concurrent expiry/renewal", err)
	}
	var conflicts int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT driver_id FROM rides WHERE status IN ('ACCEPTED','ARRIVED','STARTED') GROUP BY driver_id HAVING count(*)>1) x`).Scan(&conflicts); err != nil || conflicts != 0 {
		t.Fatal("authoritative assignment conflict", err)
	}
	result := map[string]any{"provider": "Firebase Auth Emulator (unsigned test credentials)", "drivers": n, "duration_seconds": measuredDuration.Seconds(), "completed_rides": completed, "gps_attempts": gpsAttempts.Load(), "gps_failures": gpsFailures.Load(), "gps_p95_ms": stage9Percentile(gpsLatency), "creation_p95_ms": stage9Percentile(createLatency), "offer_p95_ms": stage9Percentile(offerLatency), "lifecycle_p95_ms": stage9Percentile(lifecycleLatency), "assignment_conflicts": conflicts, "concurrent_expiry_reconnects": reconnected, "expiry_to_reconnect_total_p95_ms": reconnectP95}
	result["setup_started_unix"] = float64(screenStarted.UnixNano()) / 1e9
	result["measurement_started_unix"] = float64(measured.UnixNano()) / 1e9
	result["measurement_ended_unix"] = float64(measured.Add(measuredDuration).UnixNano()) / 1e9
	result["completed_unix"] = float64(time.Now().UnixNano()) / 1e9
	result["resource_guards"] = "1 GiB available host memory; 5 GiB host disk; OOM; sustained VM swap; fresh complete evidence"
	data, _ := json.MarshalIndent(result, "", "  ")
	if path := os.Getenv("STAGE9_RESULT_FILE"); path != "" {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Log(string(data))
	if gpsFailures.Load() != 0 {
		t.Fatal("GPS failures observed")
	}
}

// Connected drivers retain the normal location cadence while later fixtures
// join. Setup time must not age earlier supply out before measurement starts.
func stage9RampGPS(ctx context.Context, apis []string, drivers []*stage9LoadDriver) error {
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for worker := 0; worker < 16; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := worker; i < len(drivers); i += 16 {
				d := drivers[i]
				status, _ := stage84PostJSON(ctx, apis[i%2]+"/driver/location", map[string]any{"lat": 17.385, "lng": 78.4867, "accuracy": 5, "seq": d.sequence.Add(1), "session_id": d.session, "instance_id": d.instance}, d.token)
				if status != 202 {
					errs <- fmt.Errorf("location status %d", status)
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		return err
	}
	return nil
}
