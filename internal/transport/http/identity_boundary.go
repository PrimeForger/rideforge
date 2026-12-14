package httptransport

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/application/identity"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var authResults = promauto.NewCounterVec(prometheus.CounterOpts{Name: "rideforge_auth_requests_total", Help: "Authentication boundary outcomes."}, []string{"outcome"})
var authLatency = promauto.NewHistogram(prometheus.HistogramOpts{Name: "rideforge_auth_duration_seconds", Help: "Credential verification and internal account resolution latency.", Buckets: prometheus.DefBuckets})

type routePolicy struct {
	driver, operational, continuation, gps, fresh bool
	limit                                         int
}

var businessPolicies = map[string]routePolicy{
	"/rides":                   {limit: 30},
	"/driver/online":           {driver: true, operational: true, limit: 30},
	"/driver/offline":          {driver: true, limit: 30},
	"/driver/location":         {driver: true, continuation: true, gps: true, limit: 120},
	"/driver/location/session": {driver: true, continuation: true, limit: 30},
	"/ws/driver":               {driver: true, continuation: true, limit: 30},
	"/driver/rides/accept":     {driver: true, operational: true, fresh: true, limit: 60},
	"/driver/rides/reject":     {driver: true, limit: 60},
	"/driver/rides/arrive":     {driver: true, continuation: true, limit: 60},
	"/driver/rides/start":      {driver: true, continuation: true, limit: 60},
	"/driver/rides/complete":   {driver: true, continuation: true, limit: 60},
	"/driver/push-token":       {driver: true, fresh: true, limit: 20},
}

// BearerCredential deliberately accepts exactly one bounded header and no URL credentials.
func BearerCredential(r *http.Request) (string, error) {
	headers := r.Header.Values("Authorization")
	if len(headers) != 1 || len(headers[0]) > 8199 || !strings.HasPrefix(headers[0], "Bearer ") {
		return "", ports.ErrUnauthenticated
	}
	token := strings.TrimPrefix(headers[0], "Bearer ")
	if token == "" || strings.IndexFunc(token, func(c rune) bool { return c <= 32 || c >= 127 }) >= 0 {
		return "", ports.ErrUnauthenticated
	}
	return token, nil
}
func boundaryError(w http.ResponseWriter, err error) {
	code, message := 503, "authentication unavailable"
	switch {
	case errors.Is(err, ports.ErrUnauthenticated):
		code, message = 401, "authentication required"
	case errors.Is(err, ports.ErrForbidden):
		code, message = 403, "access denied"
	case errors.Is(err, ports.ErrAccountNotProvisioned):
		code, message = 403, "account bootstrap required"
	case errors.Is(err, ports.ErrRateLimited):
		code, message = 429, "rate limit exceeded"
	}
	authResults.WithLabelValues(http.StatusText(code)).Inc()
	if code == 401 {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	http.Error(w, message, code)
}
func driverAllowed(p ports.Principal, policy routePolicy) bool {
	if p.DriverID == uuid.Nil {
		return false
	}
	if policy.operational {
		return p.DriverApproval == "APPROVED"
	}
	if policy.continuation {
		return p.DriverApproval == "APPROVED" || (p.DriverApproval == "SUSPENDED" && p.ActiveAssignment)
	}
	return true
}

// SecureHandler is the API's default-deny outer boundary. No public business routes exist.
func SecureHandler(next http.Handler, service *identity.Service, limiter ports.AbuseLimiter, app ports.AppVerifier, appMode string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		observed := false
		defer func() {
			if !observed {
				authLatency.Observe(time.Since(started).Seconds())
			}
		}()
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		path := r.URL.Path
		if r.URL.RawQuery != "" {
			http.Error(w, "query parameters are not supported", http.StatusBadRequest)
			return
		}
		policy, known := businessPolicies[path]
		bootstrap := path == "/accounts/bootstrap"
		if !known && !bootstrap {
			boundaryError(w, ports.ErrUnauthenticated)
			return
		}
		if r.Header.Get("Origin") != "" {
			boundaryError(w, ports.ErrForbidden)
			return
		}
		// Never trust forwarded headers; peer-IP is supplementary to account limits.
		peer, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			peer = r.RemoteAddr
		}
		ipLimit := 60000
		if bootstrap {
			ipLimit = 10
		}
		peerScope := "business"
		if bootstrap {
			peerScope = "bootstrap"
		}
		allowed, err := limiter.Allow(r.Context(), "peer:"+peerScope+":"+peer, ipLimit, time.Minute)
		if err != nil {
			boundaryError(w, ports.ErrIdentityUnavailable)
			return
		}
		if !allowed {
			authResults.WithLabelValues("rate_limited").Inc()
			http.Error(w, "rate limit exceeded", 429)
			return
		}
		if appMode != "off" {
			if app == nil {
				boundaryError(w, ports.ErrIdentityUnavailable)
				return
			}
			err = app.VerifyApp(r.Context(), r.Header.Get("X-Firebase-AppCheck"))
			if err != nil {
				authResults.WithLabelValues("app_check_rejected").Inc()
				if appMode == "enforce" {
					boundaryError(w, err)
					return
				}
			}
		}
		raw, err := BearerCredential(r)
		if err != nil {
			boundaryError(w, err)
			return
		}
		var p ports.Principal
		if bootstrap {
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", 405)
				return
			}
			p, err = service.Bootstrap(r.Context(), raw)
		} else {
			p, err = service.Authenticate(r.Context(), raw, false, policy.gps)
		}
		if err != nil {
			boundaryError(w, err)
			return
		}
		if bootstrap {
			w.Header().Set("Content-Type", "application/json")
			response := map[string]any{"account_id": p.AccountID, "authorization_revision": p.Revision, "credential_expires_at": p.ExpiresAt}
			if p.RiderID != uuid.Nil {
				response["rider_id"] = p.RiderID
			}
			if p.DriverID != uuid.Nil {
				response["driver_id"] = p.DriverID
				response["driver_approval"] = p.DriverApproval
			}
			authResults.WithLabelValues("bootstrap_accepted").Inc()
			_ = json.NewEncoder(w).Encode(response)
			return
		}
		if policy.driver && !driverAllowed(p, policy) || !policy.driver && p.RiderID == uuid.Nil {
			boundaryError(w, ports.ErrForbidden)
			return
		}
		allowed, err = limiter.Allow(r.Context(), "account:"+p.AccountID.String()+":"+path, policy.limit, time.Minute)
		if err != nil {
			boundaryError(w, ports.ErrIdentityUnavailable)
			return
		}
		if !allowed {
			authResults.WithLabelValues("rate_limited").Inc()
			http.Error(w, "rate limit exceeded", 429)
			return
		}
		if policy.fresh {
			if err := service.VerifyFresh(r.Context(), raw); err != nil {
				boundaryError(w, err)
				return
			}
		}
		authResults.WithLabelValues("accepted").Inc()
		authLatency.Observe(time.Since(started).Seconds())
		observed = true
		next.ServeHTTP(w, r.WithContext(ports.WithPrincipal(r.Context(), p)))
	})
}
