//go:build integration

package main

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestLifecycleGeneratorBoundsAndEarlyCorrelation(t *testing.T) {
	var active, peak atomic.Int32
	err := runBoundedSetup(context.Background(), 50, 4, func(context.Context, int) error {
		n := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); n > old; old = peak.Load() {
			if peak.CompareAndSwap(old, n) {
				break
			}
		}
		return nil
	})
	if err != nil || peak.Load() > 4 {
		t.Fatalf("setup bound %v %d", err, peak.Load())
	}
	c := newLifecycleCorrelator(2)
	o := baselineOffer{rideID: "expected", receivedAt: time.Now(), ackSent: true}
	c.offer(o)
	ch, err := c.register("expected")
	if err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-ch:
		if got.rideID != "expected" {
			t.Fatal("mis-correlated offer")
		}
	default:
		t.Fatal("early offer lost")
	}
	c.offer(baselineOffer{rideID: "expired", receivedAt: time.Now().Add(-time.Minute)})
	c.offer(baselineOffer{rideID: "unknown", receivedAt: time.Now()})
	c.mu.Lock()
	if len(c.pending) > 2 || c.dropped != 1 {
		t.Fatal("pending expiry/bound failed")
	}
	c.mu.Unlock()
	if phaseForDriver(3, 10, 5*time.Second) != 1500*time.Millisecond {
		t.Fatal("phase is not deterministic")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := runBoundedSetup(ctx, 5, 2, func(context.Context, int) error { t.Fatal("work started after cancellation"); return nil }); err == nil {
		t.Fatal("cancellation lost")
	}
}

func TestLifecycleResourceStopCancelsSchedulingAndJoins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stop")
	ctx, stop := lifecycleStopContext(context.Background(), path)
	if err := os.WriteFile(path, []byte("stop"), 0600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("stop file did not cancel scheduling")
	}
	stop()
	stop()
	if waitScheduled(ctx, time.Now().Add(time.Minute)) {
		t.Fatal("cancelled scheduler started work")
	}
}

func TestLifecycleSupplyAndPostCompletionPause(t *testing.T) {
	if validateLifecycleSupply(4, []int{1, 99}) == nil {
		t.Fatal("aggregate supply hid a market shortage")
	}
	if validateLifecycleSupply(1, []int{10, 0}) == nil {
		t.Fatal("unauthorized market admitted")
	}
	if err := validateLifecycleSupply(2, []int{25, 25}); err != nil {
		t.Fatal(err)
	}
	d := &baselineDriver{}
	now := time.Now()
	d.availableAfter.Store(now.Add(time.Second).UnixNano())
	if !simulatedGPSPaused(d, now) {
		t.Fatal("post-completion pause restored availability too early")
	}
	d.busy.Store(true)
	if simulatedGPSPaused(d, now) {
		t.Fatal("availability pause suppressed active-trip tracking")
	}
	d.busy.Store(false)
	if simulatedGPSPaused(d, now.Add(2*time.Second)) {
		t.Fatal("expired pause stranded driver")
	}
}

func TestLifecycleMeasurementDurationBounds(t *testing.T) {
	t.Setenv("STAGE853_LIFECYCLE", "1")
	t.Setenv("STAGE85B_DURATION", "30m")
	if got := baselineEnvDuration(t, "STAGE85B_DURATION", time.Second); got != 30*time.Minute {
		t.Fatalf("sustained duration = %s", got)
	}
	t.Setenv("STAGE85B_DURATION", "60m")
	if got := baselineEnvDuration(t, "STAGE85B_DURATION", time.Second); got != time.Hour {
		t.Fatalf("endurance duration = %s", got)
	}
	t.Setenv("STAGE85B_GPS_INTERVAL", "5s")
	if got := baselineEnvDuration(t, "STAGE85B_GPS_INTERVAL", time.Second); got != 5*time.Second {
		t.Fatalf("GPS duration = %s", got)
	}
}
