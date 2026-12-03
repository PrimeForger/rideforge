package redis

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDriverSessionRegistryFencesOlderSession(t *testing.T) {
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_REDIS_ADDR is required")
		}
		t.Skip("RIDEFORGE_TEST_REDIS_ADDR is unset")
	}
	client, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer client.GetRaw().Close()
	registry := NewDriverSessionRegistry(client, time.Minute)
	ctx := context.Background()
	driverID := uuid.New()
	first, second := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}, DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	t.Cleanup(func() { _ = client.GetRaw().Del(ctx, driverSessionKey(driverID)).Err() })
	if err := registry.Register(ctx, driverID, first); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(ctx, driverID, second); err != nil {
		t.Fatal(err)
	}
	if ok, err := registry.Refresh(ctx, driverID, first); err != nil || ok {
		t.Fatalf("old session refresh = %v, %v", ok, err)
	}
	if ok, err := registry.Remove(ctx, driverID, first); err != nil || ok {
		t.Fatalf("old session removal = %v, %v", ok, err)
	}
	got, err := registry.Lookup(ctx, driverID)
	if err != nil || got == nil || *got != second {
		t.Fatalf("new session after stale cleanup = %+v, %v", got, err)
	}
	if ok, err := registry.Refresh(ctx, driverID, second); err != nil || !ok {
		t.Fatalf("current refresh = %v, %v", ok, err)
	}
	if ok, err := registry.Remove(ctx, driverID, second); err != nil || !ok {
		t.Fatalf("current removal = %v, %v", ok, err)
	}
	if got, err := registry.Lookup(ctx, driverID); err != nil || got != nil {
		t.Fatalf("removed route = %+v, %v", got, err)
	}
}

func TestDriverSessionRegistryExpiresAbandonedRoute(t *testing.T) {
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_REDIS_ADDR is required")
		}
		t.Skip("RIDEFORGE_TEST_REDIS_ADDR is unset")
	}
	client, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer client.GetRaw().Close()
	registry := NewDriverSessionRegistry(client, 50*time.Millisecond)
	id := uuid.New()
	session := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	ctx := context.Background()
	if err := registry.Register(ctx, id, session); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Second); ; {
		current, err := registry.Lookup(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if current == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("abandoned route did not expire")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
