package handlers

import (
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRiderCannotCreateForAnotherRider(t *testing.T) {
	r := httptest.NewRequest("POST", "/rides", strings.NewReader(`{"rider_id":"`+uuid.NewString()+`","pickup_latitude":1,"pickup_longitude":1,"destination_latitude":2,"destination_longitude":2}`))
	r = r.WithContext(ports.WithPrincipal(r.Context(), ports.Principal{AccountID: uuid.New(), RiderID: uuid.New()}))
	w := httptest.NewRecorder()
	NewRideHandler(nil).CreateRide(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}
func TestDriverCannotMutateOtherDriver(t *testing.T) {
	p := ports.Principal{AccountID: uuid.New(), DriverID: uuid.New()}
	for _, path := range []string{"/driver/online", "/driver/offline", "/driver/push-token"} {
		t.Run(path, func(t *testing.T) {
			r := httptest.NewRequest("POST", path, strings.NewReader(`{"driver_id":"`+uuid.NewString()+`"}`))
			r = r.WithContext(ports.WithPrincipal(r.Context(), p))
			w := httptest.NewRecorder()
			h := NewDriverHandler(nil, nil, nil, nil, uuid.New(), "")
			switch path {
			case "/driver/online":
				h.GoOnline(w, r)
			case "/driver/offline":
				h.GoOffline(w, r)
			default:
				h.RegisterPushToken(w, r)
			}
			if w.Code != 403 {
				t.Fatal(w.Code)
			}
		})
	}
}

func TestUnavailableDriverCommandIsStateConflict(t *testing.T) {
	w := httptest.NewRecorder()
	writeCommandError(w, ports.ErrDriverUnavailable)
	if w.Code != 409 {
		t.Fatalf("availability state returned %d want 409", w.Code)
	}
}
