package realtime

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/google/uuid"
)

// One producer per API sweeps at most 128 authoritative pending offers per
// second. It shares the existing bounded delivery queue/workers, never queries
// on GPS, and does not create a goroutine or timer for every connected driver.
// Full-sweep latency depends on pending-set size, queue pressure and DB health.
func (s *OfferRouteSubscriber) recoverConnected(ctx context.Context, work chan<- offerRouteWork) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	afterRide, afterDriver := uuid.Nil, uuid.Nil
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		queryCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		offers, err := s.offers.ListEligiblePage(queryCtx, afterRide, afterDriver, 128)
		cancel()
		if err != nil {
			observability.OfferRouteEventsTotal.WithLabelValues("connected_scan_failed").Inc()
			continue
		}
		if len(offers) < 128 {
			afterRide, afterDriver = uuid.Nil, uuid.Nil
		} else {
			last := offers[len(offers)-1]
			afterRide, afterDriver = last.RideID, last.DriverID
		}
		for _, offer := range offers {
			sessionID, ok := s.hub.recoverySession(offer.DriverID)
			if !ok {
				continue
			}
			raw, err := json.Marshal(OfferRouteInstruction{RideID: offer.RideID, DriverID: offer.DriverID, SessionID: sessionID, Generation: offer.Generation})
			if err != nil {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case work <- offerRouteWork{raw: raw, recovery: true}:
			default:
				observability.OfferRouteEventsTotal.WithLabelValues("connected_queue_full").Inc()
			}
		}
	}
}
