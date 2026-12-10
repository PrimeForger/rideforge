package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type recoveryPageRequest struct {
	ride, driver uuid.UUID
	limit        int
}
type recoveryPageReader struct {
	calls  chan recoveryPageRequest
	offers []ports.EligibleOffer
	index  int
}

func (*recoveryPageReader) GetEligible(context.Context, uuid.UUID, uuid.UUID) (*ports.EligibleOffer, error) {
	return nil, nil
}
func (*recoveryPageReader) ListEligible(context.Context, uuid.UUID, int) ([]ports.EligibleOffer, error) {
	return nil, nil
}
func (r *recoveryPageReader) ListEligiblePage(ctx context.Context, ride, driver uuid.UUID, limit int) ([]ports.EligibleOffer, error) {
	r.index++
	select {
	case r.calls <- recoveryPageRequest{ride, driver, limit}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	switch r.index {
	case 1:
		return nil, errors.New("injected bounded page failure")
	case 2:
		return r.offers, nil
	case 3:
		return []ports.EligibleOffer{{RideID: uuid.New(), DriverID: uuid.New(), Generation: 1, ExpiresAt: time.Now().Add(time.Minute)}}, nil
	default:
		<-ctx.Done()
		return nil, ctx.Err()
	}
}
func TestConnectedRecoveryPagingPressureAndCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	driver := uuid.New()
	hub := NewHub()
	hub.clients[driver] = &Client{session: redis.DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}, done: make(chan struct{})}
	reader := &recoveryPageReader{calls: make(chan recoveryPageRequest, 1)}
	for range 128 {
		reader.offers = append(reader.offers, ports.EligibleOffer{RideID: uuid.New(), DriverID: driver, Generation: 1, ExpiresAt: time.Now().Add(time.Minute)})
	}
	subscriber := &OfferRouteSubscriber{hub: hub, offers: reader}
	work := make(chan offerRouteWork, 1)
	done := make(chan struct{})
	go func() { defer close(done); subscriber.recoverConnected(ctx, work) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("recovery producer did not stop")
		}
	}()
	var requests []recoveryPageRequest
	for range 4 {
		select {
		case request := <-reader.calls:
			requests = append(requests, request)
		case <-ctx.Done():
			t.Fatal("bounded page sequence timed out")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("in-flight page ignored cancellation")
	}
	last := reader.offers[len(reader.offers)-1]
	if requests[0].ride != uuid.Nil || requests[1].ride != uuid.Nil || requests[2].ride != last.RideID || requests[2].driver != last.DriverID || requests[3].ride != uuid.Nil || requests[3].driver != uuid.Nil {
		t.Fatal("failure/cursor advance/wrap semantics changed")
	}
	for _, request := range requests {
		if request.limit != 128 {
			t.Fatal("unbounded recovery page")
		}
	}
	if len(work) != 1 {
		t.Fatal("queue pressure changed the configured capacity")
	}
	item := <-work
	var instruction OfferRouteInstruction
	if !item.recovery || json.Unmarshal(item.raw, &instruction) != nil || instruction.DriverID != driver || instruction.SessionID != hub.clients[driver].session.SessionID {
		t.Fatal("recovery queue lost current local identity")
	}
}
