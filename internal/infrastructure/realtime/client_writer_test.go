package realtime

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/config"
	redisinfra "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type writerOfferReader struct {
	offer *ports.EligibleOffer
	err   error
}

func (r *writerOfferReader) GetEligible(context.Context, uuid.UUID, uuid.UUID) (*ports.EligibleOffer, error) {
	return r.offer, r.err
}
func (*writerOfferReader) ListEligible(context.Context, uuid.UUID, int) ([]ports.EligibleOffer, error) {
	return nil, nil
}
func (*writerOfferReader) ListEligiblePage(context.Context, uuid.UUID, uuid.UUID, int) ([]ports.EligibleOffer, error) {
	return nil, nil
}

func TestOfferWriterEligibilityAndSessionFences(t *testing.T) {
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("Redis required")
		}
		t.Skip("Redis not configured")
	}
	for _, scenario := range []string{"valid", "missing", "stale_generation", "read_error", "replaced_session", "cancelled_before_queue"} {
		t.Run(scenario, func(t *testing.T) {
			rc, err := redisinfra.NewClient(addr)
			if err != nil {
				t.Fatal(err)
			}
			defer rc.GetRaw().Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			driver := uuid.New()
			offer := ports.EligibleOffer{RideID: uuid.New(), DriverID: driver, Generation: 1, ExpiresAt: time.Now().Add(time.Minute)}
			eligible := offer
			reader := &writerOfferReader{offer: &eligible}
			switch scenario {
			case "missing":
				reader.offer = nil
			case "stale_generation":
				eligible.Generation = 2
			case "read_error":
				reader.err = errors.New("injected offer read failure")
			}
			hub := NewHub()
			registry := redisinfra.NewDriverSessionRegistry(rc, time.Minute)
			ready := make(chan *Client, 1)
			upgrader := websocket.Upgrader{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				conn, err := upgrader.Upgrade(w, r, nil)
				if err != nil {
					return
				}
				client := NewClient(driver, redisinfra.DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}, conn, hub, nil, nil, registry, reader, nil, nil, &config.RealtimeConfig{})
				ready <- client
				_ = client.Start(ctx)
			}))
			defer server.Close()
			defer hub.CloseAll()
			conn, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_ = conn.SetReadDeadline(time.Now().Add(time.Second))
			var welcome map[string]any
			if err := conn.ReadJSON(&welcome); err != nil {
				t.Fatal(err)
			}
			client := <-ready
			replacement := redisinfra.DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
			if scenario == "replaced_session" {
				if err := registry.RegisterConnection(ctx, driver, replacement); err != nil {
					t.Fatal(err)
				}
				defer func() {
					cleanup, done := context.WithTimeout(context.Background(), time.Second)
					defer done()
					_, _ = registry.Remove(cleanup, driver, replacement)
					_, _ = registry.RemoveLocation(cleanup, driver, replacement)
				}()
			}
			callCtx, done := context.WithCancel(ctx)
			defer done()
			if scenario == "cancelled_before_queue" {
				done()
			}
			written := client.SendOffer(callCtx, offer)
			if written != (scenario == "valid") {
				t.Fatalf("writer outcome=%v for %s", written, scenario)
			}
			if written {
				var frame struct {
					Type string            `json:"type"`
					Data map[string]string `json:"data"`
				}
				if err := conn.ReadJSON(&frame); err != nil || frame.Type != "ride.offer.received" || frame.Data["ride_id"] != offer.RideID.String() {
					t.Fatal("successful write lacked expected socket frame")
				}
			}
			if scenario == "replaced_session" {
				select {
				case <-client.done:
				case <-time.After(time.Second):
					t.Fatal("obsolete socket not closed")
				}
				owner, err := registry.Lookup(ctx, driver)
				if err != nil || owner == nil || *owner != replacement {
					t.Fatal("old writer removed new owner")
				}
			} else {
				select {
				case <-client.done:
					t.Fatal("ordinary unavailable offer closed healthy socket")
				default:
				}
			}
		})
	}
}
