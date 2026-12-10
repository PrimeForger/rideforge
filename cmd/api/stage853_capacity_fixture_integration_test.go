//go:build integration

package main

import (
	"context"
	"math"
	"time"
)

// A driver owns at most one waiting packet. Backpressure never crosses its next
// GPS deadline, creates no goroutines, and leaves release to the acquiring caller.
func capacityAcquireGPSSlot(ctx context.Context, slots chan struct{}, deadline time.Time, maxWait time.Duration) (bool, bool) {
	if ctx.Err() != nil || !time.Now().Before(deadline) {
		return false, false
	}
	select {
	case slots <- struct{}{}:
		return true, false
	default:
	}
	if maxWait <= 0 {
		return false, false
	}
	wait := min(maxWait, time.Until(deadline))
	if wait <= 0 {
		return false, false
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case slots <- struct{}{}:
		return true, true
	case <-ctx.Done():
		return false, true
	case <-timer.C:
		return false, true
	}
}

// These synthetic fixture helpers never alter production ranking or geography.
func capacityFixturePoint(lat, lng float64, index int, distributed bool) (float64, float64) {
	if !distributed {
		return lat, lng
	}
	return lat + float64(index%32-16)*.002, lng + float64(index/32-16)*.002
}

func capacityAPIEndpoints(values ...string) []string {
	var endpoints []string
	for _, value := range values {
		if value == "" {
			continue
		}
		found := false
		for _, old := range endpoints {
			if old == value {
				found = true
				break
			}
		}
		if !found {
			endpoints = append(endpoints, value)
		}
	}
	return endpoints
}
func capacityEndpoint(endpoints []string, index int, balanced bool) string {
	if balanced {
		return endpoints[index%len(endpoints)]
	}
	return endpoints[0]
}

func capacityMotionPoint(lat, lng float64, elapsed time.Duration, index int, moving bool) (float64, float64) {
	if !moving {
		return lat, lng
	}
	phase := elapsed.Seconds()*2*math.Pi/600 + float64(index)*.1
	return lat + .001*math.Sin(phase), lng + .001*math.Cos(phase)
}
