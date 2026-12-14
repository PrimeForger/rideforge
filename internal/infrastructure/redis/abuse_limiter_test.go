package redis

import (
	"context"
	"github.com/google/uuid"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestDistributedAbuseLimitAndExpiry(t *testing.T) {
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("Redis required")
		}
		t.Skip("Redis not configured")
	}
	a, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer a.GetRaw().Close()
	b, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer b.GetRaw().Close()
	limiters := []*AbuseLimiter{NewAbuseLimiter(a.GetRaw()), NewAbuseLimiter(b.GetRaw())}
	var allowed atomic.Int64
	var wg sync.WaitGroup
	key := "fixture:" + uuid.NewString()
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ok, err := limiters[i%2].Allow(context.Background(), key, 10, 300*time.Millisecond)
			if err != nil {
				t.Error(err)
			}
			if ok {
				allowed.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if allowed.Load() != 10 {
		t.Fatalf("distributed quota granted %d, want 10", allowed.Load())
	}
	time.Sleep(350 * time.Millisecond)
	if ok, err := limiters[0].Allow(context.Background(), key, 10, time.Second); err != nil || !ok {
		t.Fatal("expired limiter did not recover", err)
	}
}
