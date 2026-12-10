package realtime

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/config"
	redisinfra "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type cancellationOfferReader struct {
	entered  chan struct{}
	canceled chan struct{}
	once     sync.Once
}

func (r *cancellationOfferReader) GetEligible(ctx context.Context, _, _ uuid.UUID) (*ports.EligibleOffer, error) {
	r.once.Do(func() { close(r.entered) })
	<-ctx.Done()
	close(r.canceled)
	return nil, ctx.Err()
}

func (*cancellationOfferReader) ListEligible(context.Context, uuid.UUID, int) ([]ports.EligibleOffer, error) {
	return nil, nil
}

func (*cancellationOfferReader) ListEligiblePage(context.Context, uuid.UUID, uuid.UUID, int) ([]ports.EligibleOffer, error) {
	return nil, nil
}

func TestOfferValidationHonorsCallerCancellation(t *testing.T) {
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("Redis is required")
		}
		t.Skip("Redis is not configured")
	}
	rc, err := redisinfra.NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rc.GetRaw().Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	t.Cleanup(cancel)
	hub := NewHub()
	reader := &cancellationOfferReader{entered: make(chan struct{}), canceled: make(chan struct{})}
	registry := redisinfra.NewDriverSessionRegistry(rc, time.Minute)
	driverID := uuid.New()
	ready := make(chan *Client, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		conn, err := upgrader.Upgrade(w, request, nil)
		if err != nil {
			return
		}
		client := NewClient(driverID, redisinfra.DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}, conn, hub, nil, nil, registry, reader, nil, nil, &config.RealtimeConfig{})
		ready <- client
		_ = client.Start(ctx)
	}))
	t.Cleanup(func() { cancel(); hub.CloseAll(); server.Close() })
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	var welcome map[string]any
	if err := conn.ReadJSON(&welcome); err != nil {
		t.Fatal(err)
	}
	client := <-ready
	callCtx, done := context.WithCancel(ctx)
	defer done()
	result := make(chan bool, 1)
	go func() {
		result <- client.SendOffer(callCtx, ports.EligibleOffer{RideID: uuid.New(), DriverID: driverID, Generation: 1, ExpiresAt: time.Now().Add(time.Second)})
	}()
	select {
	case <-reader.entered:
	case <-ctx.Done():
		t.Fatal("writer did not begin validation")
	}
	done()
	select {
	case <-reader.canceled:
	case <-time.After(time.Second):
		t.Fatal("offer validation outlived its caller deadline")
	}
	select {
	case written := <-result:
		if written {
			t.Fatal("canceled validation reported a write")
		}
	case <-ctx.Done():
		t.Fatal("canceled SendOffer did not return")
	}
}

func TestOfferRecoveryBudgetAndAcknowledgement(t *testing.T) {
	client := &Client{}
	offer := ports.EligibleOffer{RideID: uuid.New(), Generation: 1, ExpiresAt: time.Now().Add(time.Minute)}
	if !client.claimRecovery(offer, false) || client.claimRecovery(offer, false) {
		t.Fatal("recovery must acquire once and respect cooldown")
	}
	key := offerIdentity{offer.RideID, offer.Generation}
	for range 2 {
		state := client.recovery[key]
		state.next = time.Time{}
		client.recovery[key] = state
		if !client.claimRecovery(offer, false) {
			t.Fatal("bounded retry was skipped")
		}
	}
	if client.claimRecovery(offer, false) {
		t.Fatal("recovery exceeded three attempts")
	}
	offer.Generation++
	if !client.claimRecovery(offer, false) {
		t.Fatal("old generation suppressed a new offer")
	}
	client.acknowledgeOffer(offer)
	if client.claimRecovery(offer, false) {
		t.Fatal("acknowledged offer retried")
	}
	for len(client.recovery) < maxTrackedRecoveryOffers {
		candidate := offer
		candidate.RideID = uuid.New()
		if !client.claimRecovery(candidate, false) {
			t.Fatal("valid cache slot was rejected")
		}
	}
	offer.RideID = uuid.New()
	if client.claimRecovery(offer, false) {
		t.Fatal("recovery tracking grew past its cap")
	}
	for key, state := range client.recovery {
		state.expiresAt = time.Now().Add(-time.Second)
		client.recovery[key] = state
	}
	if !client.claimRecovery(offer, false) || len(client.recovery) != 1 {
		t.Fatal("expired tracking was retained")
	}
}
