package observability

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/config"
)

func TestProfilingSecurityAndBounds(t *testing.T) {
	for _, addr := range []string{":6060", "0.0.0.0:6060", "10.0.0.1:6060", "localhost:6060", "127.0.0.1:0"} {
		if _, err := StartProfiling(context.Background(), config.ProfilingConfig{Enabled: true, Address: addr, MaxSeconds: 1}); err == nil {
			t.Fatalf("unsafe address %s accepted", addr)
		}
	}
	stop, err := StartProfiling(context.Background(), config.ProfilingConfig{})
	if err != nil || stop(context.Background()) != nil {
		t.Fatal("disabled profiling did not remain inert")
	}
	for path, want := range map[string]int{"/debug/pprof/profile?seconds=31": 400, "/debug/pprof/heap?seconds=31": 400, "/debug/pprof/trace": 404, "/debug/pprof/heap": 200} {
		w := httptest.NewRecorder()
		profilingMux(2).ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != want {
			t.Fatalf("%s: %d", path, w.Code)
		}
	}
}
