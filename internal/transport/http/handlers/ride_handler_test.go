package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

func TestCreateRideRejectsInvalidOrClientSelectedGeography(t *testing.T) {
	id := uuid.NewString()
	for _, tc := range []struct{ name, body string }{
		{"missing destination", `{"rider_id":"` + id + `","pickup_latitude":0,"pickup_longitude":0}`},
		{"legacy client region", `{"rider_id":"` + id + `","pickup_latitude":0,"pickup_longitude":0,"destination_latitude":0,"destination_longitude":0,"from_region":"ANY"}`},
		{"invalid destination", `{"rider_id":"` + id + `","pickup_latitude":0,"pickup_longitude":0,"destination_latitude":0,"destination_longitude":181}`},
		{"multiple JSON objects", `{"rider_id":"` + id + `","pickup_latitude":0,"pickup_longitude":0,"destination_latitude":0,"destination_longitude":0}{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPost, "/rides", strings.NewReader(tc.body))
			request = request.WithContext(ports.WithPrincipal(request.Context(), ports.Principal{AccountID: uuid.New(), RiderID: uuid.MustParse(id)}))
			response := httptest.NewRecorder()
			NewRideHandler(nil).CreateRide(response, request)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}
