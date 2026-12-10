//go:build integration

package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBenchmarkFailureCategoriesDoNotExposePayloads(t *testing.T) {
	for status, want := range map[int]string{401: "authentication_rejection", 403: "authentication_rejection", 409: "session_sequence_or_status_rejection", 429: "rate_limit_rejection", 500: "server_error", 503: "dependency_unavailable"} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(status) }))
		o := &baselineObservations{limit: 1}
		baselineMeasuredPost(context.Background(), o, "gps_busy", s.URL, map[string]any{}, "", time.Time{})
		s.Close()
		v, _ := o.snapshot()
		if len(v) != 1 || v[0].ErrorCategory != want {
			t.Fatalf("HTTP%d: %+v", status, v)
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	url := "http://" + l.Addr().String()
	l.Close()
	o := &baselineObservations{limit: 2}
	baselineMeasuredPost(context.Background(), o, "gps", url, nil, "", time.Time{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	baselineMeasuredPost(ctx, o, "gps", url, nil, "", time.Time{})
	v, _ := o.snapshot()
	if v[0].ErrorCategory != "connection_failure" || v[1].ErrorCategory != "generator_shutdown" {
		t.Fatalf("transport categories %+v", v)
	}
}
