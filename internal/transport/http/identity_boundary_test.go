package httptransport

import (
	"context"
	"errors"
	"github.com/ashadashraf/ride-hail-app/internal/application/identity"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type boundaryVerifier struct{ err error }

func (v boundaryVerifier) Verify(context.Context, string) (ports.VerifiedIdentity, error) {
	return ports.VerifiedIdentity{Issuer: "trusted", Subject: "opaque", ExpiresAt: time.Now().Add(time.Hour)}, v.err
}
func (v boundaryVerifier) VerifyCurrent(c context.Context, s string) (ports.VerifiedIdentity, error) {
	return v.Verify(c, s)
}

type boundaryRepository struct {
	p   ports.Principal
	err error
}

func (r boundaryRepository) Resolve(context.Context, ports.VerifiedIdentity) (ports.Principal, error) {
	return r.p, r.err
}
func (r boundaryRepository) Bootstrap(c context.Context, i ports.VerifiedIdentity) (ports.Principal, error) {
	return r.Resolve(c, i)
}

type boundaryLimiter struct {
	allowed bool
	err     error
}

func (l boundaryLimiter) Allow(context.Context, string, int, time.Duration) (bool, error) {
	return l.allowed, l.err
}
func TestDefaultDenyAndDependencyFailures(t *testing.T) {
	for _, tc := range []struct {
		name, path, credential          string
		verifyErr, resolveErr, redisErr error
		rate                            bool
		want                            int
	}{
		{name: "missing", path: "/rides", rate: true, want: 401},
		{name: "invalid", path: "/rides", credential: "Bearer token", verifyErr: ports.ErrUnauthenticated, rate: true, want: 401},
		{name: "provider unavailable", path: "/rides", credential: "Bearer token", verifyErr: ports.ErrIdentityUnavailable, rate: true, want: 503},
		{name: "database unavailable", path: "/rides", credential: "Bearer token", resolveErr: ports.ErrIdentityUnavailable, rate: true, want: 503},
		{name: "suspended", path: "/rides", credential: "Bearer token", resolveErr: ports.ErrForbidden, rate: true, want: 403},
		{name: "redis unavailable", path: "/rides", redisErr: errors.New("offline"), want: 503},
		{name: "rate limit", path: "/rides", want: 429},
		{name: "unknown route", path: "/new-business-route", credential: "Bearer token", rate: true, want: 401},
		{name: "URL credentials rejected", path: "/ws/driver?token=untrusted", credential: "Bearer token", rate: true, want: 400},
		{name: "rider allowed", path: "/rides", credential: "Bearer token", rate: true, want: 204},
		{name: "rider cannot drive", path: "/driver/online", credential: "Bearer token", rate: true, want: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := boundaryRepository{p: ports.Principal{AccountID: uuid.New(), RiderID: uuid.New()}, err: tc.resolveErr}
			called := false
			next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if _, ok := ports.PrincipalFromContext(r.Context()); !ok {
					t.Fatal("missing trusted principal")
				}
				w.WriteHeader(204)
			})
			h := SecureHandler(next, identity.NewService(boundaryVerifier{tc.verifyErr}, repo), boundaryLimiter{tc.rate, tc.redisErr}, nil, "off")
			r := httptest.NewRequest("POST", tc.path, nil)
			if tc.credential != "" {
				r.Header.Set("Authorization", tc.credential)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatalf("got %d want %d", w.Code, tc.want)
			}
			if called != (tc.want == 204) {
				t.Fatal("denied request reached handler")
			}
		})
	}
}
func TestStrictBearerCredential(t *testing.T) {
	for _, raw := range []string{"", "Bearer ", "Basic abc", "Bearer a b", "Bearer a\tb", "Bearer " + strings.Repeat("a", 8193)} {
		r := httptest.NewRequest("GET", "/rides", nil)
		r.Header.Set("Authorization", raw)
		if _, err := BearerCredential(r); err == nil {
			t.Fatalf("accepted malformed header of length %d", len(raw))
		}
	}
	r := httptest.NewRequest("GET", "/rides?token=anything", nil)
	r.Header.Add("Authorization", "Bearer a")
	r.Header.Add("Authorization", "Bearer b")
	if _, err := BearerCredential(r); err == nil {
		t.Fatal("duplicate credentials accepted")
	}
	r.Header.Set("Authorization", "Bearer opaque")
	if got, err := BearerCredential(r); got != "opaque" || err != nil {
		t.Fatal(got, err)
	}
}
func TestDriverApprovalPolicies(t *testing.T) {
	for _, state := range []string{"PENDING", "APPROVED", "REJECTED", "SUSPENDED"} {
		p := ports.Principal{AccountID: uuid.New(), DriverID: uuid.New(), DriverApproval: state, ActiveAssignment: true}
		if driverAllowed(p, businessPolicies["/driver/online"]) != (state == "APPROVED") {
			t.Fatal(state)
		}
		if driverAllowed(p, businessPolicies["/driver/location"]) != (state == "APPROVED" || state == "SUSPENDED") {
			t.Fatal(state)
		}
	}
}
