//go:build integration

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBaselineScrapeIncludesProcessLineage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("process_start_time_seconds 123\nmatching_duration_seconds_count 7\n"))
	}))
	defer server.Close()
	values := baselineScrape(context.Background(), map[string]string{"worker1": server.URL})
	if values["worker1"]["process_start_time_seconds"] != 123 {
		t.Fatal("benchmark omitted process lineage")
	}
}
