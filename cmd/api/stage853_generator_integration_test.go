//go:build integration

package main

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

// runBoundedSetup owns a fixed worker pool and drains on cancellation/failure.
func runBoundedSetup(ctx context.Context, count, workers int, fn func(context.Context, int) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	jobs := make(chan int)
	fail := make(chan error, 1)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range jobs {
				if ctx.Err() != nil {
					return
				}
				if err := fn(ctx, n); err != nil {
					select {
					case fail <- fmt.Errorf("driver setup %d: %w", n, err):
					default:
					}
					cancel()
					return
				}
			}
		}()
	}
schedule:
	for i := 0; i < count; i++ {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break schedule
		}
	}
	close(jobs)
	wg.Wait()
	select {
	case err := <-fail:
		return err
	default:
		return ctx.Err()
	}
}

// Offers may precede the creation response. Only registration of the actual
// returned ride ID makes an offer eligible for a workload. All maps are bounded.
type lifecycleCorrelator struct {
	mu         sync.Mutex
	registered map[string]chan baselineOffer
	pending    map[string]baselineOffer
	limit      int
	ttl        time.Duration
	dropped    int
}

func newLifecycleCorrelator(limit int) *lifecycleCorrelator {
	return &lifecycleCorrelator{registered: map[string]chan baselineOffer{}, pending: map[string]baselineOffer{}, limit: limit, ttl: 30 * time.Second}
}
func (c *lifecycleCorrelator) expire(now time.Time) {
	for id, o := range c.pending {
		if now.Sub(o.receivedAt) > c.ttl {
			delete(c.pending, id)
			c.dropped++
		}
	}
}
func (c *lifecycleCorrelator) offer(o baselineOffer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expire(time.Now())
	if ch, ok := c.registered[o.rideID]; ok {
		select {
		case ch <- o:
		default:
		}
		return
	}
	if _, exists := c.pending[o.rideID]; exists {
		return
	}
	if len(c.pending) >= c.limit {
		c.dropped++
		return
	}
	c.pending[o.rideID] = o
}
func (c *lifecycleCorrelator) register(id string) (<-chan baselineOffer, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expire(time.Now())
	if ch, ok := c.registered[id]; ok {
		return ch, nil
	}
	if len(c.registered) >= c.limit {
		return nil, fmt.Errorf("registered ride bound exhausted")
	}
	ch := make(chan baselineOffer, 1)
	c.registered[id] = ch
	if o, ok := c.pending[id]; ok {
		ch <- o
		delete(c.pending, id)
	}
	return ch, nil
}

// phaseForDriver distributes phases reproducibly; it is not scheduling jitter
// that can silently change the offered cadence after an overloaded request.
func phaseForDriver(index, count int, interval time.Duration) time.Duration {
	return time.Duration(index) * interval / time.Duration(count)
}
func waitScheduled(ctx context.Context, at time.Time) bool {
	timer := time.NewTimer(max(0, time.Until(at)))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// A guard stops scheduling before bounded draining; it never kills measurements
// before the caller can persist partial/censored results.
func lifecycleStopContext(parent context.Context, path string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	if path == "" {
		return ctx, cancel
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(250 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := os.Stat(path); err == nil {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, func() { cancel(); <-done }
}

// Supply feasibility is conservative and market-specific. Unknown/unauthorized
// drivers do not inflate the fixture's available population.
func validateLifecycleSupply(expectedOccupied float64, eligibleByMarket []int) error {
	if len(eligibleByMarket) == 0 {
		return fmt.Errorf("no configured markets")
	}
	for market, n := range eligibleByMarket {
		if expectedOccupied/float64(len(eligibleByMarket)) > float64(n)*0.8 {
			return fmt.Errorf("market %d has insufficient authorized supply for declared occupancy", market)
		}
	}
	return nil
}
func simulatedGPSPaused(d *baselineDriver, now time.Time) bool {
	return !d.busy.Load() && now.UnixNano() < d.availableAfter.Load()
}
