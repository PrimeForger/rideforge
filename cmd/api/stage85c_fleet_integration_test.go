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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/lib/pq"
	goredis "github.com/redis/go-redis/v9"
)

// The external harness kills API1 after the ready barrier and releases the
// replacement cohort only after recording the actual process death. All dials
// and HTTP validations share sixteen workers, including synchronized bursts.
func TestStage85CFleetFailover(t *testing.T) {
	if os.Getenv("STAGE85C_FLEET") != "1" {
		t.Skip("explicit disposable fleet campaign required")
	}
	if os.Getenv("STAGE85B_DISPOSABLE") != "1" {
		t.Fatal("disposable fixture required")
	}
	n := baselineEnvInt(t, "STAGE85C_FLEET_SIZE", 50, 1, 500)
	mode := os.Getenv("STAGE85C_FLEET_MODE")
	if mode != "burst" && mode != "jitter" {
		t.Fatal("fleet mode must be burst or jitter")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	db, err := sql.Open("postgres", os.Getenv("POSTGRES_TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rdb := goredis.NewClient(&goredis.Options{Addr: os.Getenv("REDIS_TEST_ADDR")})
	defer rdb.Close()
	api1, api2, secret := os.Getenv("STAGE84_API1_URL"), os.Getenv("STAGE84_API2_URL"), os.Getenv("DRIVER_WS_JWT_SECRET")
	type driver struct {
		id           uuid.UUID
		old, current map[string]string
		conn         *websocket.Conn
		elapsed      float64
	}
	drivers := make([]driver, n)
	defer func() {
		for i := range drivers {
			if drivers[i].conn != nil {
				_ = drivers[i].conn.Close()
			}
		}
	}()
	connect := func(c context.Context, api string, d *driver) (map[string]string, error) {
		token := stage84Token(d.id, secret)
		conn, _, err := websocket.DefaultDialer.DialContext(c, "ws"+strings.TrimPrefix(api, "http")+"/ws/driver", http.Header{"Authorization": []string{"Bearer " + token}})
		if err != nil {
			return nil, fmt.Errorf("dial failed")
		}
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		var welcome struct {
			Type string            `json:"type"`
			Data map[string]string `json:"data"`
		}
		if err := conn.ReadJSON(&welcome); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("welcome failed")
		}
		if welcome.Type != "driver.location.session" || welcome.Data["session_id"] == "" {
			_ = conn.Close()
			return nil, fmt.Errorf("invalid welcome")
		}
		if d.conn != nil {
			_ = d.conn.Close()
		}
		d.conn = conn
		return welcome.Data, nil
	}
	run := func(c context.Context, fn func(int) error) error {
		jobs := make(chan int)
		errs := make(chan error, n)
		var wg sync.WaitGroup
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					if err := fn(i); err != nil {
						errs <- err
					}
				}
			}()
		}
		for i := range drivers {
			select {
			case jobs <- i:
			case <-c.Done():
				close(jobs)
				wg.Wait()
				return c.Err()
			}
		}
		close(jobs)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				return err
			}
		}
		return nil
	}
	defer func() {
		cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
		defer stop()
		ids := make([]string, 0, n)
		for i := range drivers {
			if drivers[i].conn != nil {
				_ = drivers[i].conn.Close()
			}
			if drivers[i].id != uuid.Nil {
				ids = append(ids, drivers[i].id.String())
			}
		}
		if len(ids) == 0 {
			return
		}
		if err := run(cleanup, func(i int) error {
			if drivers[i].id == uuid.Nil {
				return nil
			}
			status, _ := stage84PostJSON(cleanup, api2+"/driver/offline", map[string]any{"driver_id": drivers[i].id}, "")
			if status != 202 {
				return fmt.Errorf("offline cleanup=%d", status)
			}
			return nil
		}); err != nil {
			t.Errorf("fleet cleanup: %v", err)
			return
		}
		if err := stage84Eventually(cleanup, func() (bool, error) {
			var pending bool
			err := db.QueryRowContext(cleanup, `SELECT EXISTS(SELECT 1 FROM outbox_events e WHERE e.aggregate_id=ANY($1::uuid[]) AND (NOT e.published OR NOT EXISTS(SELECT 1 FROM processed_events p WHERE p.event_id=(e.payload->>'id')::uuid AND p.consumer_name='matching-service')))`, pq.Array(ids)).Scan(&pending)
			return !pending, err
		}); err != nil {
			t.Errorf("fleet cleanup drain: %v", err)
			return
		}
		for _, id := range ids {
			if rdb.SIsMember(cleanup, "drivers:online", id).Val() || rdb.ZScore(cleanup, "drivers:geo", id).Err() != goredis.Nil {
				t.Error("offline fleet retained available supply")
				return
			}
		}
		// Retain processed markers until whole disposable-project reset: a
		// consumer may still be committing its offset after marker persistence.
		for _, query := range []string{`DELETE FROM outbox_events WHERE aggregate_id=ANY($1::uuid[])`, `DELETE FROM drivers WHERE id=ANY($1::uuid[])`} {
			if _, err := db.ExecContext(cleanup, query, pq.Array(ids)); err != nil {
				t.Errorf("fleet fixture deletion: %v", err)
				return
			}
		}
		for _, id := range ids {
			if err := rdb.Del(cleanup, "driver:"+id, "driver:heartbeat:"+id, "driver:session:"+id, "driver:location_session:"+id, "driver:h3_cell:"+id).Err(); err != nil {
				t.Errorf("fleet Redis cleanup: %v", err)
				return
			}
		}
	}()
	for i := range drivers {
		drivers[i].id = uuid.New()
		if _, err := db.ExecContext(ctx, `INSERT INTO drivers(id,status) VALUES($1,'OFFLINE')`, drivers[i].id); err != nil {
			t.Fatal(err)
		}
		if status, _ := stage84PostJSON(ctx, api1+"/driver/online", map[string]any{"driver_id": drivers[i].id, "lat": 17.385, "lng": 78.4867}, ""); status != 202 {
			t.Fatalf("online=%d", status)
		}
	}
	if err := run(ctx, func(i int) error { d := &drivers[i]; s, err := connect(ctx, api1, d); d.old = s; return err }); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(os.Getenv("STAGE85C_FLEET_READY"), []byte("initial fleet connected"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := stage84Eventually(ctx, func() (bool, error) { _, err := os.Stat(os.Getenv("STAGE85C_FLEET_RELEASE")); return err == nil, nil }); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	cohortCtx, stop := context.WithTimeout(ctx, 45*time.Second)
	defer stop()
	err = run(cohortCtx, func(i int) error {
		d := &drivers[i]
		if mode == "jitter" {
			delay := time.Until(start.Add(time.Duration((i*137)%2000) * time.Millisecond))
			if delay > 0 {
				timer := time.NewTimer(delay)
				defer timer.Stop()
				select {
				case <-timer.C:
				case <-cohortCtx.Done():
					return cohortCtx.Err()
				}
			}
		}
		current, err := connect(cohortCtx, api2, d)
		if err != nil {
			return err
		}
		d.current = current
		d.elapsed = float64(time.Since(start)) / float64(time.Millisecond)
		owner, err := rdb.Get(cohortCtx, "driver:session:"+d.id.String()).Result()
		if err != nil || owner != current["instance_id"]+":"+current["session_id"] {
			return fmt.Errorf("replacement registry mismatch")
		}
		if err := stage84Eventually(cohortCtx, func() (bool, error) {
			s, err := rdb.HGet(cohortCtx, "driver:"+d.id.String(), "status").Result()
			return s == "ONLINE", err
		}); err != nil {
			return err
		}
		location := func(session map[string]string, seq int, want int) error {
			status, _ := stage84PostJSON(cohortCtx, api2+"/driver/location", map[string]any{"lat": 17.385, "lng": 78.4867, "accuracy": 5, "seq": seq, "instance_id": session["instance_id"], "session_id": session["session_id"]}, stage84Token(d.id, secret))
			if status != want {
				return fmt.Errorf("location status=%d want=%d", status, want)
			}
			return nil
		}
		if err := location(d.old, 2, 409); err != nil {
			return err
		}
		return location(current, 1, 202)
	})
	latencies := make([]float64, n)
	for i, d := range drivers {
		latencies[i] = d.elapsed
	}
	sort.Float64s(latencies)
	result := map[string]any{"drivers": n, "mode": mode, "workers": 16, "cohort_ms": float64(time.Since(start)) / float64(time.Millisecond), "welcome_p95_ms": latencies[(n-1)*95/100], "welcome_max_ms": latencies[n-1], "old_session_rejected_and_new_sequence_accepted": err == nil, "failure": err != nil, "recorded_utc": time.Now().UTC()}
	data, _ := json.MarshalIndent(result, "", "  ")
	if writeErr := os.WriteFile(os.Getenv("STAGE85C_FLEET_RESULT"), data, 0600); writeErr != nil {
		t.Fatal(writeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	if latencies[(n-1)*95/100] >= 10000 {
		t.Fatal("fleet welcome p95 exceeded predeclared ten-second budget")
	}
}
