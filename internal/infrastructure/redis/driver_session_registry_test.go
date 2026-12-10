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

func TestConnectionRegistrationReplayCannotReplaceNewOwner(t *testing.T) {
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("Redis required")
		}
		t.Skip("Redis not configured")
	}
	client, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.GetRaw().Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	registry := NewDriverSessionRegistry(client, time.Minute)
	for _, connection := range []bool{false, true} {
		t.Run(map[bool]string{false: "http_location", true: "socket_and_location"}[connection], func(t *testing.T) {
			id := uuid.New()
			keys := []string{driverLocationSessionKey(id)}
			register := registry.RegisterLocation
			if connection {
				keys = []string{driverSessionKey(id), driverLocationSessionKey(id)}
				register = registry.RegisterConnection
			}
			t.Cleanup(func() { _ = client.GetRaw().Del(context.Background(), keys...).Err() })
			first := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
			second := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
			if err := register(ctx, id, first); err != nil {
				t.Fatal(err)
			}
			if err := register(ctx, id, second); err != nil {
				t.Fatal(err)
			}
			// Replay the first command with its original absent predecessor, as a
			// transport retry would. This is a command replay, not a packet-loss test.
			got, err := registerDriverSession.Run(ctx, client.GetRaw(), keys, first.encoded(), "", time.Minute.Milliseconds()).Int()
			if err != nil || got != 0 {
				t.Fatalf("stale replay=%d/%v", got, err)
			}
			for _, key := range keys {
				if got := client.GetRaw().Get(ctx, key).Val(); got != second.encoded() {
					t.Fatal("stale registration replaced current owner")
				}
			}
			if connection {
				httpOwner := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
				if err := registry.RegisterLocation(ctx, id, httpOwner); err != nil {
					t.Fatal(err)
				}
				got, err := registerDriverSession.Run(ctx, client.GetRaw(), keys, second.encoded(), first.encoded(), time.Minute.Milliseconds()).Int()
				if err != nil || got != 1 {
					t.Fatalf("idempotent replay=%d/%v", got, err)
				}
				if got := client.GetRaw().Get(ctx, keys[1]).Val(); got != httpOwner.encoded() {
					t.Fatal("socket retry displaced independent HTTP location session")
				}
			}
		})
	}
	if err := registry.RegisterConnection(ctx, uuid.Nil, DriverSession{}); err == nil {
		t.Fatal("invalid owner accepted")
	}
}
