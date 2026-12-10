//go:build integration

package main

import (
	"sync"
	"testing"
	"time"
)

func TestBaselineObservationWindowUsesRequestStarts(t *testing.T) {
	start := time.Unix(100, 0)
	end := start.Add(time.Second)
	observations := &baselineObservations{limit: 10}
	observations.record("gps", start.Add(-time.Millisecond), start.Add(time.Millisecond), 202, 0, "")
	observations.record("gps", start, end.Add(time.Second), 202, 0, "")
	observations.record("gps", start.Add(time.Millisecond), end.Add(time.Second), 0, 0, "deadline")
	observations.record("gps", end, end.Add(time.Second), 202, 0, "")
	observations.record("online", start, end, 202, 0, "")
	window := observations.window("gps", start, end)
	if len(window) != 2 || window[0].HTTPStatus != 202 || window[1].ErrorCategory != "deadline" {
		t.Fatalf("start cohort includes wrong requests: %+v", window)
	}
	if window[0].LatencyMS != 2000 {
		t.Fatalf("drained request latency=%v", window[0].LatencyMS)
	}
	window[0].HTTPStatus = 500
	if observations.window("gps", start, end)[0].HTTPStatus != 202 {
		t.Fatal("returned window aliases collector storage")
	}
}

func TestBaselineObservationsRemainBoundedUnderConcurrency(t *testing.T) {
	observations := &baselineObservations{limit: 8}
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); now := time.Now(); observations.record("gps", now, now, 202, 0, "") }()
	}
	wg.Wait()
	all, dropped := observations.snapshot()
	if len(all) != 8 || dropped != 24 {
		t.Fatalf("retained=%d dropped=%d", len(all), dropped)
	}
}
