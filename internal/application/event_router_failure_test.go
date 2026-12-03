package application

import (
	"errors"
	"testing"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/google/uuid"
)

func TestEventRouterRejectsPermanentEnvelopeErrors(t *testing.T) {
	router := &EventRouter{}
	for _, envelope := range []appevents.Envelope{
		{Type: "ride.requested"},
		{ID: "invalid", Type: "ride.requested"},
		{ID: uuid.NewString(), Type: "unknown.event"},
	} {
		if err := router.Handle(t.Context(), envelope); !appevents.IsPermanent(err) {
			t.Fatalf("envelope=%+v err=%v, want permanent", envelope, err)
		}
	}
}

func TestInvalidEventDataIsPermanent(t *testing.T) {
	if err := decodeEventData(appevents.Envelope{Data: map[string]any{"ride_id": make(chan int)}}, new(struct{})); !appevents.IsPermanent(err) {
		t.Fatalf("decode error=%v, want permanent", err)
	}
	if _, err := parseUUID("invalid", "ride_id"); !appevents.IsPermanent(err) {
		t.Fatalf("UUID error=%v, want permanent", err)
	}
	if err := appevents.Permanent(errors.New("invalid")); !appevents.IsPermanent(err) {
		t.Fatalf("permanent error=%v", err)
	}
}
