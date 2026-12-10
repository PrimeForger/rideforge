package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/google/uuid"
)

type lifecycleRecorder struct {
	calls int
	owner uuid.UUID
}

func (s *lifecycleRecorder) AdvanceRide(_ context.Context, _ uuid.UUID, owner uuid.UUID, next ride.Status) (*ride.Ride, error) {
	s.calls++
	s.owner = owner
	return &ride.Ride{Status: next}, nil
}

func TestLifecycleRequiresCommandScopeAndBindsIdentity(t *testing.T) {
	secret := strings.Repeat("s", 32)
	id := uuid.New()
	for _, tc := range []struct {
		name, token, body string
		status            int
	}{
		{"missing", "", `{"ride_id":"` + uuid.NewString() + `"}`, 401},
		{"nil_ride", signedDriverToken(t, id.String(), "rideforge-driver-lifecycle", time.Now().Add(time.Minute).Unix(), secret), `{"ride_id":"` + uuid.Nil.String() + `"}`, 400},
		{"trailing_body", signedDriverToken(t, id.String(), "rideforge-driver-lifecycle", time.Now().Add(time.Minute).Unix(), secret), `{"ride_id":"` + uuid.NewString() + `"} {}`, 400},
		{"oversized_body", signedDriverToken(t, id.String(), "rideforge-driver-lifecycle", time.Now().Add(time.Minute).Unix(), secret), `{"ride_id":"` + uuid.NewString() + `","padding":"` + strings.Repeat("x", 5000) + `"}`, 400},
		{"expired", signedDriverToken(t, id.String(), "rideforge-driver-lifecycle", time.Now().Add(-time.Minute).Unix(), secret), `{"ride_id":"` + uuid.NewString() + `"}`, 401},
		{"invalid", "invalid.token.signature", `{"ride_id":"` + uuid.NewString() + `"}`, 401},
		{"ws_scope", signedDriverToken(t, id.String(), "rideforge-driver-ws", time.Now().Add(time.Minute).Unix(), secret), `{"ride_id":"` + uuid.NewString() + `"}`, 401},
		{"foreign_body", signedDriverToken(t, id.String(), "rideforge-driver-lifecycle", time.Now().Add(time.Minute).Unix(), secret), `{"ride_id":"` + uuid.NewString() + `","driver_id":"` + uuid.NewString() + `"}`, 403},
		{"valid", signedDriverToken(t, id.String(), "rideforge-driver-lifecycle", time.Now().Add(time.Minute).Unix(), secret), `{"ride_id":"` + uuid.NewString() + `"}`, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &lifecycleRecorder{}
			h := NewRideLifecycleHandler(s, secret)
			r := httptest.NewRequest(http.MethodPost, "/driver/rides/arrive", strings.NewReader(tc.body))
			if tc.token != "" {
				r.Header.Set("Authorization", "Bearer "+tc.token)
			}
			w := httptest.NewRecorder()
			h.Arrive(w, r)
			if w.Code != tc.status {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if tc.status == 200 && (s.calls != 1 || s.owner != id) {
				t.Fatal("unbound command identity")
			}
			if tc.status != 200 && s.calls != 0 {
				t.Fatal("unauthorized command reached service")
			}
		})
	}
}
