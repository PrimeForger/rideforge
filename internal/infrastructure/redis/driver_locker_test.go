package redis

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestDriverLockerContention(t *testing.T) {
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_REDIS_ADDR required")
		}
		t.Skip("Redis not configured")
	}
	first, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer first.GetRaw().Close()
	second, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer second.GetRaw().Close()
	ctx := context.Background()
	driver := uuid.New()
	defer first.GetRaw().Del(ctx, driverLockKey(driver))
	lockers := []*RedisDriverLocker{NewRedisDriverLocker(first, DriverLockerOptions{LockTTL: time.Minute}), NewRedisDriverLocker(second, DriverLockerOptions{LockTTL: time.Minute})}
	owners := []uuid.UUID{uuid.New(), uuid.New()}
	var acquired [2]bool
	var errs [2]error
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range lockers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			acquired[i], errs[i] = lockers[i].Reserve(ctx, driver, owners[i])
		}(i)
	}
	close(start)
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("normal conflict returned error: %v", err)
		}
	}
	if acquired[0] == acquired[1] {
		t.Fatalf("want exactly one winner: %v", acquired)
	}
	winner := 0
	if acquired[1] {
		winner = 1
	}
	loser := 1 - winner
	if ok, err := lockers[loser].Release(ctx, driver, owners[loser]); err != nil || ok {
		t.Fatalf("loser release: %v %v", ok, err)
	}
	if ok, err := lockers[winner].Release(ctx, driver, owners[winner]); err != nil || !ok {
		t.Fatalf("winner release: %v %v", ok, err)
	}
	if ok, err := lockers[winner].Release(ctx, driver, owners[winner]); err != nil || ok {
		t.Fatalf("duplicate release: %v %v", ok, err)
	}
	if ok, err := lockers[0].Reserve(ctx, driver, owners[0]); err != nil || !ok {
		t.Fatalf("old acquisition: %v/%v", ok, err)
	}
	// Set an already-past expiry so the test needs no scheduling sleep.
	if err := first.GetRaw().PExpireAt(ctx, driverLockKey(driver), time.Unix(1, 0)).Err(); err != nil {
		t.Fatal(err)
	}
	if ok, err := lockers[1].Reserve(ctx, driver, owners[1]); err != nil || !ok {
		t.Fatalf("reacquisition: %v/%v", ok, err)
	}
	if ok, err := lockers[0].Release(ctx, driver, owners[0]); err != nil || ok {
		t.Fatalf("stale release: %v/%v", ok, err)
	}
	if ok, err := lockers[1].Release(ctx, driver, owners[1]); err != nil || !ok {
		t.Fatalf("new owner lost reservation: %v/%v", ok, err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if ok, err := lockers[0].Reserve(cancelled, driver, owners[0]); ok || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled reserve: %v %v", ok, err)
	}
	if err := first.GetRaw().Close(); err != nil {
		t.Fatal(err)
	}
	if ok, err := lockers[0].Reserve(ctx, driver, owners[0]); ok || err == nil {
		t.Fatalf("closed client: %v %v", ok, err)
	}
}
