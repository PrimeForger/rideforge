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
	"sync"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	_ "github.com/lib/pq"
	goredis "github.com/redis/go-redis/v9"
)

// TestStage85TwoMarkets exercises geography through the independently running
// Stage 8.4 APIs and workers, using only synthetic disposable boundaries.
func TestStage85TwoMarkets(t *testing.T) {
	api1, api2 := os.Getenv("STAGE84_API1_URL"), os.Getenv("STAGE84_API2_URL")
	dsn, secret := os.Getenv("POSTGRES_TEST_DSN"), os.Getenv("DRIVER_WS_JWT_SECRET")
	redisAddr := os.Getenv("REDIS_TEST_ADDR")
	if api1 == "" || api2 == "" || dsn == "" || redisAddr == "" || secret == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_STAGE84_TESTS") == "1" {
			t.Fatal("four-process API URLs, PostgreSQL DSN and JWT secret are required")
		}
		t.Skip("four-process topology is not configured")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.PingContext(ctx); err != nil {
		t.Fatal(err)
	}
	rdb := goredis.NewClient(&goredis.Options{Addr: redisAddr})
	t.Cleanup(func() { _ = rdb.Close() })
	if err := rdb.Ping(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	for _, api := range []string{api1, api2} {
		response, err := http.Get(api + "/metrics")
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("API readiness %s: %d", api, response.StatusCode)
		}
	}

	type market struct {
		lat, lng                     float64
		country, region, area, route uuid.UUID
		driver                       uuid.UUID
		ws                           *websocket.Conn
		ride                         string
		demandCell                   string
		eligibleLat                  float64
	}
	markets := []*market{
		{lat: 11.25, lng: 21.25, country: uuid.New(), region: uuid.New(), area: uuid.New(), route: uuid.New(), driver: uuid.New()},
		{lat: -11.25, lng: -21.25, country: uuid.New(), region: uuid.New(), area: uuid.New(), route: uuid.New(), driver: uuid.New()},
	}
	unauthorized := uuid.New()
	h3 := geo.NewH3Service(8, 1)
	center, err := h3.CenterCell(markets[0].lat, markets[0].lng)
	if err != nil {
		t.Fatal(err)
	}
	ring, err := h3.CellsInRing(center, 1)
	if err != nil {
		t.Fatal(err)
	}
	neighbor := make(map[string]struct{}, len(ring))
	for _, cell := range ring {
		neighbor[cell] = struct{}{}
	}
	for delta := 0.002; delta <= 0.012; delta += 0.001 {
		cell, err := h3.CenterCell(markets[0].lat+delta, markets[0].lng)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := neighbor[cell]; ok {
			markets[0].eligibleLat = markets[0].lat + delta
			break
		}
	}
	if markets[0].eligibleLat == 0 {
		t.Fatal("could not find adjacent H3 cell for eligible driver")
	}
	t.Cleanup(func() {
		cleanupCtx, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		for _, id := range []uuid.UUID{markets[0].driver, markets[1].driver, unauthorized} {
			status, _ := stage84PostJSON(cleanupCtx, api1+"/driver/offline", map[string]any{"driver_id": id}, "")
			if status == http.StatusAccepted {
				if err := stage84Eventually(cleanupCtx, func() (bool, error) {
					var handled bool
					err := db.QueryRowContext(cleanupCtx, `SELECT EXISTS(SELECT 1 FROM outbox_events WHERE aggregate_id=$1 AND event_type='driver.offline') AND NOT EXISTS(SELECT 1 FROM outbox_events e WHERE e.aggregate_id=$1 AND e.event_type='driver.offline' AND (NOT e.published OR NOT EXISTS(SELECT 1 FROM processed_events p WHERE p.event_id=(e.payload->>'id')::uuid AND p.consumer_name='matching-service')))`, id).Scan(&handled)
					return handled, err
				}); err != nil {
					t.Errorf("offline fixture event did not drain before deletion: %v", err)
				}
			}
			cell, _ := rdb.Get(cleanupCtx, "driver:h3_cell:"+id.String()).Result()
			if cell != "" {
				_ = rdb.SRem(cleanupCtx, "drivers:h3:"+cell, id.String()).Err()
			}
			_ = rdb.ZRem(cleanupCtx, "drivers:geo", id.String()).Err()
			_ = rdb.Del(cleanupCtx, "driver:h3_cell:"+id.String()).Err()
		}
		for _, m := range markets {
			if m.ws != nil {
				_ = m.ws.Close()
			}
			if m.ride != "" {
				_, _ = db.ExecContext(cleanupCtx, `DELETE FROM ride_driver_offers WHERE ride_id=$1`, m.ride)
				_, _ = db.ExecContext(cleanupCtx, `DELETE FROM outbox_events WHERE aggregate_id=$1`, m.ride)
				_, _ = db.ExecContext(cleanupCtx, `DELETE FROM rides WHERE id=$1`, m.ride)
			}
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM driver_region_authorizations WHERE driver_id=$1`, m.driver)
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM service_area_routes WHERE id=$1`, m.route)
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM service_areas WHERE id=$1`, m.area)
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM administrative_regions WHERE id=$1`, m.region)
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM countries WHERE id=$1`, m.country)
			_, _ = db.ExecContext(cleanupCtx, `DELETE FROM drivers WHERE id=$1`, m.driver)
		}
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM drivers WHERE id=$1`, unauthorized)
	})

	for _, m := range markets {
		polygon := fmt.Sprintf("MULTIPOLYGON(((%f %f,%f %f,%f %f,%f %f,%f %f)))",
			m.lng-.2, m.lat-.2, m.lng+.2, m.lat-.2, m.lng+.2, m.lat+.2, m.lng-.2, m.lat+.2, m.lng-.2, m.lat-.2)
		for _, step := range []struct {
			q    string
			args []any
		}{
			{`INSERT INTO countries (id,code,name) VALUES ($1,$2,$2)`, []any{m.country, m.country.String()}},
			{`INSERT INTO administrative_regions (id,country_id,code,name,boundary) VALUES ($1,$2,$3,$3,ST_Multi(ST_GeomFromText($4,4326)))`, []any{m.region, m.country, m.region.String(), polygon}},
			{`INSERT INTO service_areas (id,name,boundary,status) VALUES ($1,$2,ST_Multi(ST_GeomFromText($3,4326)),'ACTIVE')`, []any{m.area, m.area.String(), polygon}},
			{`INSERT INTO service_area_routes (id,origin_area_id,destination_area_id,active) VALUES ($1,$2,$2,true)`, []any{m.route, m.area}},
			{`INSERT INTO drivers (id,status,status_revision) VALUES ($1,'OFFLINE',0)`, []any{m.driver}},
			{`INSERT INTO driver_region_authorizations (driver_id,administrative_region_id,active) VALUES ($1,$2,true)`, []any{m.driver, m.region}},
		} {
			if _, err := db.ExecContext(ctx, step.q, step.args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO drivers (id,status,status_revision) VALUES ($1,'OFFLINE',0)`, unauthorized); err != nil {
		t.Fatal(err)
	}

	connectDriver := func(id uuid.UUID, lat, lng float64, api string) *websocket.Conn {
		t.Helper()
		if status, body := stage84PostJSON(ctx, api+"/driver/online", map[string]any{"driver_id": id, "lat": lat, "lng": lng}, ""); status != http.StatusAccepted {
			t.Fatalf("go online: %d %s", status, body)
		}
		if err := stage84Eventually(ctx, func() (bool, error) {
			value, err := rdb.HGet(ctx, "driver:"+id.String(), "status").Result()
			return value == "ONLINE", err
		}); err != nil {
			t.Fatal(err)
		}
		token := stage84Token(id, secret)
		header := http.Header{"Authorization": []string{"Bearer " + token}}
		ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(api2, "http")+"/ws/driver", header)
		if err != nil {
			t.Fatal(err)
		}
		_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		var welcome struct {
			Type string            `json:"type"`
			Data map[string]string `json:"data"`
		}
		if err := ws.ReadJSON(&welcome); err != nil {
			t.Fatal(err)
		}
		if welcome.Type != "driver.location.session" {
			t.Fatalf("unexpected session message: %s", welcome.Type)
		}
		if status, body := stage84PostJSON(ctx, api+"/driver/location", map[string]any{
			"driver_id": id, "lat": lat, "lng": lng, "accuracy": 5, "speed": 0, "bearing": 0,
			"seq": 1, "instance_id": welcome.Data["instance_id"], "session_id": welcome.Data["session_id"],
		}, token); status != http.StatusAccepted {
			t.Fatalf("location: %d %s", status, body)
		}
		return ws
	}
	markets[0].ws = connectDriver(markets[0].driver, markets[0].eligibleLat, markets[0].lng, api1)
	markets[1].ws = connectDriver(markets[1].driver, markets[1].lat, markets[1].lng, api2)
	unauthorizedWS := connectDriver(unauthorized, markets[0].lat, markets[0].lng, api1)
	defer unauthorizedWS.Close()

	// Both APIs receive a ride at the same time; neither worker has a market assignment.
	var wg sync.WaitGroup
	errCh := make(chan error, len(markets))
	for i, m := range markets {
		wg.Add(1)
		go func(i int, m *market) {
			defer wg.Done()
			api := []string{api1, api2}[i]
			status, body := stage84PostJSON(ctx, api+"/rides", map[string]any{
				"rider_id": uuid.New(), "pickup_latitude": m.lat, "pickup_longitude": m.lng,
				"destination_latitude": m.lat, "destination_longitude": m.lng,
			}, "")
			if status != http.StatusCreated {
				errCh <- fmt.Errorf("market %d ride status=%d body=%s", i, status, body)
				return
			}
			var created struct {
				RideID string `json:"ride_id"`
			}
			if err := json.Unmarshal(body, &created); err != nil {
				errCh <- err
				return
			}
			m.ride = created.RideID
		}(i, m)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	for i, m := range markets {
		if err := stage84Eventually(ctx, func() (bool, error) {
			projection, err := rdb.HGetAll(ctx, "demand:ride:"+m.ride).Result()
			if err != nil {
				return false, err
			}
			m.demandCell = projection["cell"]
			return projection["active"] == "1" && m.demandCell != "", nil
		}); err != nil {
			t.Fatalf("market %d demand projection: %v", i, err)
		}
		driverCell, err := rdb.Get(ctx, "driver:h3_cell:"+m.driver.String()).Result()
		if err != nil || (i == 0 && driverCell == m.demandCell) || (i == 1 && driverCell != m.demandCell) {
			t.Fatalf("market %d pickup demand cell=%q driver cell=%q err=%v", i, m.demandCell, driverCell, err)
		}
		_ = m.ws.SetReadDeadline(time.Now().Add(25 * time.Second))
		var offer struct {
			Type string            `json:"type"`
			Data map[string]string `json:"data"`
		}
		if err := m.ws.ReadJSON(&offer); err != nil {
			t.Fatalf("market %d offer: %v", i, err)
		}
		if offer.Type != "ride.offer.received" || offer.Data["ride_id"] != m.ride {
			t.Fatalf("market %d received wrong offer: %+v", i, offer)
		}
		var offerCount, unauthorizedCount int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM ride_driver_offers WHERE ride_id=$1 AND driver_id=$2`, m.ride, m.driver).Scan(&offerCount); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM ride_driver_offers WHERE ride_id=$1 AND driver_id=$2`, m.ride, unauthorized).Scan(&unauthorizedCount); err != nil {
			t.Fatal(err)
		}
		if offerCount != 1 || unauthorizedCount != 0 {
			t.Fatalf("market %d authoritative offers: eligible=%d unauthorized=%d", i, offerCount, unauthorizedCount)
		}
		if status, body := stage84PostJSON(ctx, []string{api1, api2}[i]+"/driver/rides/accept", map[string]any{"ride_id": m.ride, "driver_id": m.driver.String()}, stage84ScopedToken(m.driver, secret, "rideforge-driver-lifecycle")); status != http.StatusAccepted {
			t.Fatalf("market %d accept: %d %s", i, status, body)
		}
		if err := stage84Eventually(ctx, func() (bool, error) {
			var driver sql.NullString
			var status string
			err := db.QueryRowContext(ctx, `SELECT status,driver_id FROM rides WHERE id=$1`, m.ride).Scan(&status, &driver)
			return status == "ACCEPTED" && driver.Valid && driver.String == m.driver.String(), err
		}); err != nil {
			t.Fatalf("market %d assignment: %v", i, err)
		}
	}
	if markets[0].demandCell == markets[1].demandCell {
		t.Fatal("separated markets shared a demand cell")
	}
	if os.Getenv("STAGE853_COMPLETE_GEOGRAPHY") == "1" {
		// Both assignments already exist. Advance each operation concurrently,
		// with a barrier between stages, proving overlapping STARTED trips.
		for _, operation := range []string{"arrive", "start", "complete"} {
			errors := make(chan error, len(markets))
			var commands sync.WaitGroup
			for i, m := range markets {
				commands.Add(1)
				go func(i int, m *market) {
					defer commands.Done()
					status, _ := stage84PostJSON(ctx, []string{api2, api1}[i]+"/driver/rides/"+operation, map[string]any{"ride_id": m.ride}, stage84ScopedToken(m.driver, secret, "rideforge-driver-lifecycle"))
					if status != 200 {
						errors <- fmt.Errorf("market %d %s status %d", i, operation, status)
					}
				}(i, m)
			}
			commands.Wait()
			close(errors)
			for err := range errors {
				t.Fatal(err)
			}
			if operation == "start" {
				var n int
				if err := db.QueryRowContext(ctx, `SELECT count(*) FROM rides WHERE id IN ($1::uuid,$2::uuid) AND status='STARTED'`, markets[0].ride, markets[1].ride).Scan(&n); err != nil || n != 2 {
					t.Fatalf("simultaneous started trips %d %v", n, err)
				}
			}
		}
		for _, m := range markets {
			if err := stage84Eventually(ctx, func() (bool, error) {
				var drained bool
				err := db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM outbox_events e WHERE aggregate_id=$1 AND event_type='ride.completed' AND published AND EXISTS(SELECT 1 FROM processed_events p WHERE p.event_id=(e.payload->>'id')::uuid AND p.consumer_name='matching-service') AND EXISTS(SELECT 1 FROM processed_events p WHERE p.event_id=(e.payload->>'id')::uuid AND p.consumer_name='demand-projection'))`, m.ride).Scan(&drained)
				return drained, err
			}); err != nil {
				t.Fatal(err)
			}
		}
		if path := os.Getenv("STAGE853_CONCURRENT_RESULT"); path != "" {
			data, _ := json.MarshalIndent(map[string]any{"completed": 2, "markets": 2, "simultaneously_started": 2, "cross_api_commands": true}, "", "  ")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i, m := range markets {
		if err := stage84Eventually(ctx, func() (bool, error) {
			active, err := rdb.HGet(ctx, "demand:ride:"+m.ride, "active").Result()
			return active == "0", err
		}); err != nil {
			t.Fatalf("market %d terminal demand: %v", i, err)
		}
	}
	if os.Getenv("STAGE85C_MOVEMENT") == "1" {
		if os.Getenv("STAGE853_COMPLETE_GEOGRAPHY") != "1" {
			t.Fatal("movement requires completed initial rides")
		}
		verifyStage85cMovement(t, ctx, db, rdb, stage85cMovementFixture{api1: api1, api2: api2, secret: secret, driver: markets[0].driver, otherDriver: markets[1].driver, destinationRegion: markets[1].region, lat: markets[1].lat, lng: markets[1].lng})
	}
	unsupportedRider := uuid.New()
	if status, _ := stage84PostJSON(ctx, api1+"/rides", map[string]any{"rider_id": unsupportedRider, "pickup_latitude": 70, "pickup_longitude": 70, "destination_latitude": 70, "destination_longitude": 70}, ""); status != http.StatusUnprocessableEntity {
		t.Fatalf("unsupported pickup status=%d", status)
	}
	var unsupportedRides int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM rides WHERE rider_id=$1`, unsupportedRider).Scan(&unsupportedRides); err != nil {
		t.Fatal(err)
	}
	if unsupportedRides != 0 {
		t.Fatalf("unsupported pickup persisted %d rides", unsupportedRides)
	}
}
