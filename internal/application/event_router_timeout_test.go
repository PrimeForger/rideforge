package application

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/events"
	"github.com/google/uuid"
)

func TestMatchingEventContractRequiresCanonicalRideIDAndRetryGeneration(t *testing.T) {
	rideID := uuid.New()
	payload, err := json.Marshal(events.MatchingStartedEvent{RideID: rideID})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"ride_id":"`+rideID.String()+`"`) {
		t.Fatalf("matching.started payload has no ride_id: %s", payload)
	}

	router := &EventRouter{}
	for _, data := range []map[string]any{
		{"ride_id": rideID.String()},
		{"ride_id": rideID.String(), "matching_generation": 0},
		{"ride_id": rideID.String(), "matching_generation": -1},
	} {
		err := router.dispatchTransactional(context.Background(), nil, appevents.Envelope{Type: "matching.retry", Data: data})
		if !appevents.IsPermanent(err) {
			t.Fatalf("invalid retry %v: got %v, want permanent error", data, err)
		}
	}

	err = router.dispatchTransactional(context.Background(), nil, appevents.Envelope{
		Type: "matching.retry",
		Data: map[string]any{"RideID": rideID.String(), "matching_generation": 1},
	})
	if !appevents.IsPermanent(err) {
		t.Fatalf("noncanonical RideID: got %v, want permanent error", err)
	}

	err = router.Handle(context.Background(), appevents.Envelope{ID: uuid.NewString(), Type: "driver.timeout"})
	if !appevents.IsPermanent(err) {
		t.Fatalf("raw timeout: got %v, want unsupported event error", err)
	}
}
