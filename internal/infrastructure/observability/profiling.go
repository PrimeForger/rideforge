package observability

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/pprof"
	"runtime"
	"strconv"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/config"
)

// StartProfiling owns a loopback-only private mux and restores runtime sampling
// on shutdown. Disabled mode opens no listener and enables no runtime sampling.
func StartProfiling(ctx context.Context, c config.ProfilingConfig) (func(context.Context) error, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if !c.Enabled {
		return func(context.Context) error { return nil }, nil
	}
	l, err := net.Listen("tcp", c.Address)
	if err != nil {
		return nil, err
	}
	oldMutex := runtime.SetMutexProfileFraction(c.MutexFraction)
	runtime.SetBlockProfileRate(c.BlockRate)
	mux := profilingMux(c.MaxSeconds)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 2 * time.Second, WriteTimeout: time.Duration(c.MaxSeconds+5) * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(l) }()
	return func(stop context.Context) error {
		err := srv.Shutdown(stop)
		if err != nil {
			_ = srv.Close()
		}
		<-done
		runtime.SetMutexProfileFraction(oldMutex)
		runtime.SetBlockProfileRate(0)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}, nil
}

func profilingMux(maxSeconds int) *http.ServeMux {
	mux := http.NewServeMux()
	bounded := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				http.Error(w, "GET required", 405)
				return
			}
			if r.URL.Query().Get("seconds") != "" {
				n, err := strconv.Atoi(r.URL.Query().Get("seconds"))
				if err != nil || n < 1 || n > maxSeconds {
					http.Error(w, "profiling duration exceeds configured bound", 400)
					return
				}
			}
			h(w, r)
		}
	}
	mux.HandleFunc("/debug/pprof/profile", bounded(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("seconds") == "" {
			q.Set("seconds", strconv.Itoa(maxSeconds))
			r.URL.RawQuery = q.Encode()
		}
		pprof.Profile(w, r)
	}))
	for _, name := range []string{"heap", "allocs", "goroutine", "mutex", "block"} {
		mux.HandleFunc("/debug/pprof/"+name, bounded(pprof.Handler(name).ServeHTTP))
	}
	return mux
}
