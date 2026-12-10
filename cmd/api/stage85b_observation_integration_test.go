//go:build integration

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"
)

// Request observations contain no request bodies or tokens. Start time defines
// the cohort, including requests that finish draining after its window closes.
type baselineObservation struct {
	Kind           string    `json:"kind"`
	StartedAt      time.Time `json:"started_utc"`
	CompletedAt    time.Time `json:"completed_utc"`
	LatencyMS      float64   `json:"latency_ms"`
	HTTPStatus     int       `json:"http_status"`
	ScheduleSlipMS float64   `json:"schedule_slip_ms,omitempty"`
	ErrorCategory  string    `json:"error_category,omitempty"`
}

type baselineObservations struct {
	mu      sync.Mutex
	values  []baselineObservation
	limit   int
	dropped int
}

func (o *baselineObservations) record(kind string, started, completed time.Time, status int, slip time.Duration, category string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.values) >= o.limit {
		o.dropped++
		return
	}
	o.values = append(o.values, baselineObservation{Kind: kind, StartedAt: started.UTC(), CompletedAt: completed.UTC(), HTTPStatus: status, LatencyMS: float64(completed.Sub(started)) / float64(time.Millisecond), ScheduleSlipMS: float64(max(0, slip)) / float64(time.Millisecond), ErrorCategory: category})
}

func (o *baselineObservations) snapshot() ([]baselineObservation, int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]baselineObservation(nil), o.values...), o.dropped
}

func (o *baselineObservations) window(kind string, start, end time.Time) []baselineObservation {
	all, _ := o.snapshot()
	var result []baselineObservation
	for _, s := range all {
		if s.Kind == kind && !s.StartedAt.Before(start) && s.StartedAt.Before(end) {
			result = append(result, s)
		}
	}
	return result
}

func baselineMeasuredPost(ctx context.Context, o *baselineObservations, kind, url string, payload any, token string, scheduled time.Time) (int, []byte) {
	requestCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	started := time.Now()
	status, body, callErr := baselineObservedHTTP(requestCtx, url, payload, token)
	category := ""
	if status == 0 {
		var networkError net.Error
		var connectionError *net.OpError
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			category = "generator_shutdown"
		case errors.Is(requestCtx.Err(), context.DeadlineExceeded):
			category = "request_timeout"
		case errors.Is(requestCtx.Err(), context.Canceled):
			category = "context_cancellation"
		case errors.As(callErr, &networkError) && networkError.Timeout():
			category = "request_timeout"
		case errors.As(callErr, &connectionError) && connectionError.Op == "dial":
			category = "connection_failure"
		default:
			category = "http_transport_failure"
		}
	} else if status >= 400 {
		switch status {
		case 401, 403:
			category = "authentication_rejection"
		case 409:
			if kind == "gps" || kind == "gps_busy" || kind == "gps_available" {
				category = "session_sequence_or_status_rejection"
			} else {
				category = "invalid_lifecycle_transition"
			}
		case 429:
			category = "rate_limit_rejection"
		case 503:
			category = "dependency_unavailable"
		default:
			if status >= 500 {
				category = "server_error"
			} else {
				category = "request_rejection"
			}
		}
	}
	slip := time.Duration(0)
	if !scheduled.IsZero() {
		slip = started.Sub(scheduled)
	}
	o.record(kind, started, time.Now(), status, slip, category)
	return status, body
}

// Keep typed transport causes for bounded categories; never retain raw errors,
// Authorization headers or request bodies in measurement diagnostics.
func baselineObservedHTTP(ctx context.Context, url string, payload any, token string) (int, []byte, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return 0, nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 65536))
	if err != nil {
		return 0, nil, err
	}
	return response.StatusCode, body, nil
}

type baselineGeneratorRuntime struct {
	Goroutines int    `json:"goroutines"`
	HeapAlloc  uint64 `json:"heap_alloc_bytes"`
	Sys        uint64 `json:"runtime_sys_bytes"`
	TotalAlloc uint64 `json:"total_alloc_bytes"`
	GCs        uint32 `json:"gc_cycles"`
	PauseNS    uint64 `json:"gc_pause_total_ns"`
}

func baselineRuntime() baselineGeneratorRuntime {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return baselineGeneratorRuntime{runtime.NumGoroutine(), m.HeapAlloc, m.Sys, m.TotalAlloc, m.NumGC, m.PauseTotalNs}
}

func baselinePhase(phase string) error {
	if path := os.Getenv("STAGE85B_PHASE_FILE"); path != "" {
		b, err := json.Marshal(map[string]any{"phase": phase, "pid": os.Getpid(), "utc": time.Now().UTC()})
		if err != nil {
			return err
		}
		return os.WriteFile(path, b, 0600)
	}
	return nil
}
