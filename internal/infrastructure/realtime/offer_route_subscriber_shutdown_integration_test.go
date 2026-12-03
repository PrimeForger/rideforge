package realtime_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/realtime"
	redisinfra "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/google/uuid"
)

func TestOfferRouteSubscriberStopInterruptsBlockedReceive(t *testing.T) {
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_REDIS_ADDR is required")
		}
		t.Skip("Redis integration address is unset")
	}
	client, err := redisinfra.NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer client.GetRaw().Close()
	subscriber := realtime.NewOfferRouteSubscriber(uuid.New(), realtime.NewOfferRouteBus(client), nil, nil, nil, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := subscriber.Start(ctx); err != nil {
		t.Fatal(err)
	}
	finished := make(chan struct{})
	go func() { subscriber.Run(ctx); close(finished) }()
	cancel()
	subscriber.Stop()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("subscriber did not stop after Redis receive was interrupted")
	}
	if subscriber.Ready() {
		t.Fatal("stopped subscriber remains ready")
	}
}
