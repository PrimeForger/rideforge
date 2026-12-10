package httptransport

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDriverWebSocketRouteIsReachable(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).RegisterRoutes(mux)
	_, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, "/ws/driver", nil))
	if pattern != "/ws/driver" {
		t.Fatalf("WebSocket route matched %q", pattern)
	}
	for _, path := range []string{"/debug/pprof/heap", "/debug/pprof/profile", "/debug/pprof/goroutine"} {
		_, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, path, nil))
		if pattern != "" {
			t.Fatalf("public profiling route registered: %s", path)
		}
	}
}
