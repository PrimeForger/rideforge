package redis

import (
	"context"
	"os"
	"testing"
	"time"
)

// CLIENT PAUSE exercises actual socket response delay, not a sleeping adapter.
// Run only against the dedicated disposable Redis integration instance.
func TestClientSocketHonorsCallerDeadline(t *testing.T) {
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
	defer client.GetRaw().Close()
	if err := client.GetRaw().Do(context.Background(), "CLIENT", "PAUSE", 1200, "ALL").Err(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = client.GetRaw().Ping(ctx).Err()
	elapsed := time.Since(start)
	// Drain the finite pause before another fixture can use the shared instance.
	recoveryCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	if recoveryErr := client.GetRaw().Ping(recoveryCtx).Err(); recoveryErr != nil {
		t.Fatal(recoveryErr)
	}
	t.Logf("socket_delay_ms=1200 caller_budget_ms=100 elapsed_ms=%.3f error=%v", float64(elapsed)/float64(time.Millisecond), err)
	if err == nil || elapsed > 600*time.Millisecond {
		t.Fatalf("caller deadline ignored: elapsed=%s error=%v", elapsed, err)
	}
}
