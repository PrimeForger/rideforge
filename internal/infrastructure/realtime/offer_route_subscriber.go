package realtime

import (
	"context"
	"encoding/json"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

type OfferRouteSubscriber struct {
	instanceID uuid.UUID
	bus        *OfferRouteBus
	registry   *redis.DriverSessionRegistry
	hub        *Hub
	offers     ports.OfferDeliveryReader
	telemetry  ports.OfferDeliveryTelemetry
	push       ports.PushNotifier
	ready      atomic.Bool
	pubsubMu   sync.Mutex
	pubsub     *goredis.PubSub
	stopped    bool
}

type offerRouteWork struct {
	raw      []byte
	recovery bool
}

func NewOfferRouteSubscriber(
	instanceID uuid.UUID,
	bus *OfferRouteBus,
	registry *redis.DriverSessionRegistry,
	hub *Hub,
	offers ports.OfferDeliveryReader,
	telemetry ports.OfferDeliveryTelemetry,
	push ports.PushNotifier,
) *OfferRouteSubscriber {
	return &OfferRouteSubscriber{
		instanceID: instanceID, bus: bus, registry: registry, hub: hub,
		offers: offers, telemetry: telemetry, push: push,
	}
}

func (s *OfferRouteSubscriber) Ready() bool { return s.ready.Load() }

// Start subscribes synchronously so the API can avoid advertising delivery
// readiness until Redis confirms its instance channel subscription.
func (s *OfferRouteSubscriber) Start(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	pubsub, err := s.bus.Subscribe(ctx, s.instanceID)
	if err != nil {
		return err
	}
	if !s.installPubSub(pubsub) {
		return context.Canceled
	}
	s.ready.Store(true)
	observability.OfferRouteSubscriberHealthy.Set(1)
	return nil
}

func (s *OfferRouteSubscriber) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	work := make(chan offerRouteWork, 256)
	var workers sync.WaitGroup
	for i := 0; i < 16; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for item := range work {
				s.handle(ctx, item.raw, item.recovery)
			}
		}()
	}
	producerDone := make(chan struct{})
	go func() { defer close(producerDone); s.recoverConnected(ctx, work) }()
	defer func() {
		cancel()
		s.ready.Store(false)
		observability.OfferRouteSubscriberHealthy.Set(0)
		s.Stop()
		<-producerDone
		close(work)
		workers.Wait()
	}()
	for ctx.Err() == nil {
		pubsub := s.currentPubSub()
		if pubsub == nil {
			return
		}
		message, err := pubsub.ReceiveMessage(ctx)
		if err == nil {
			select {
			case work <- offerRouteWork{raw: []byte(message.Payload)}:
			default:
				observability.OfferRouteEventsTotal.WithLabelValues("route_queue_full").Inc()
			}
			continue
		}
		if ctx.Err() != nil {
			return
		}
		s.ready.Store(false)
		observability.OfferRouteSubscriberHealthy.Set(0)
		observability.DriverOffersTotal.WithLabelValues("route_subscriber_failed").Inc()
		log.Printf("offer route subscriber failed: %v", err)
		_ = pubsub.Close()
		for ctx.Err() == nil {
			wait := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				wait.Stop()
				return
			case <-wait.C:
			}
			pubsub, subscribeErr := s.bus.Subscribe(ctx, s.instanceID)
			if subscribeErr == nil {
				if !s.installPubSub(pubsub) {
					return
				}
				s.ready.Store(true)
				observability.OfferRouteSubscriberHealthy.Set(1)
				break
			}
			observability.DriverOffersTotal.WithLabelValues("route_resubscribe_failed").Inc()
		}
	}
}

func (s *OfferRouteSubscriber) currentPubSub() *goredis.PubSub {
	s.pubsubMu.Lock()
	defer s.pubsubMu.Unlock()
	return s.pubsub
}

func (s *OfferRouteSubscriber) installPubSub(pubsub *goredis.PubSub) bool {
	s.pubsubMu.Lock()
	defer s.pubsubMu.Unlock()
	if s.stopped {
		_ = pubsub.Close()
		return false
	}
	s.pubsub = pubsub
	return true
}

// Stop interrupts a blocked Redis receive during API shutdown.
func (s *OfferRouteSubscriber) Stop() {
	s.pubsubMu.Lock()
	defer s.pubsubMu.Unlock()
	s.stopped = true
	s.ready.Store(false)
	if s.pubsub != nil {
		_ = s.pubsub.Close()
		s.pubsub = nil
	}
}

func (s *OfferRouteSubscriber) handle(ctx context.Context, raw []byte, recovery bool) {
	var instruction OfferRouteInstruction
	if len(raw) > 512 || json.Unmarshal(raw, &instruction) != nil || !instruction.valid() {
		observability.DriverOffersTotal.WithLabelValues("invalid_route").Inc()
		observability.OfferRouteEventsTotal.WithLabelValues("invalid_route").Inc()
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	session, err := s.registry.Lookup(ctx, instruction.DriverID)
	if err != nil {
		observability.DriverOffersTotal.WithLabelValues("route_lookup_failed").Inc()
		return
	}
	if session == nil || session.InstanceID != s.instanceID || session.SessionID != instruction.SessionID {
		observability.DriverOffersTotal.WithLabelValues("stale_route").Inc()
		observability.OfferRouteEventsTotal.WithLabelValues("stale_suppressed").Inc()
		return
	}
	offer, err := s.offers.GetEligible(ctx, instruction.RideID, instruction.DriverID)
	if err != nil {
		observability.DriverOffersTotal.WithLabelValues("route_offer_lookup_failed").Inc()
		return
	}
	if offer == nil || offer.Generation != instruction.Generation {
		observability.DriverOffersTotal.WithLabelValues("stale_route").Inc()
		observability.OfferRouteEventsTotal.WithLabelValues("stale_suppressed").Inc()
		return
	}
	sent := false
	if recovery {
		var attempted bool
		attempted, sent = s.hub.recoverOffer(ctx, instruction.DriverID, instruction.SessionID, *offer)
		if !attempted {
			return
		}
	} else {
		sent = s.hub.SendOffer(ctx, instruction.DriverID, instruction.SessionID, *offer)
	}
	if sent {
		_ = s.telemetry.RecordWebSocketWrite(ctx, instruction.RideID, instruction.DriverID, instruction.Generation)
		observability.DriverOffersTotal.WithLabelValues("ws_sent").Inc()
		observability.OfferRouteEventsTotal.WithLabelValues("ws_sent").Inc()
		if recovery {
			observability.OfferRouteEventsTotal.WithLabelValues("connected_recovered").Inc()
		}
		return
	}
	_ = s.telemetry.RecordFailure(ctx, instruction.RideID, instruction.DriverID, instruction.Generation, "ws_failed")
	observability.DriverOffersTotal.WithLabelValues("ws_failed").Inc()
	observability.OfferRouteEventsTotal.WithLabelValues("ws_failed").Inc()
	if recovery {
		return // bounded connected recovery never amplifies mobile-push attempts
	}
	// The socket can disappear between Redis lookup and local write. Only a
	// still eligible offer may be passed to the fallback provider.
	current, err := s.offers.GetEligible(ctx, instruction.RideID, instruction.DriverID)
	if err != nil || current == nil || current.Generation != instruction.Generation {
		return
	}
	if err := s.push.SendRideOffer(ctx, instruction.RideID, instruction.DriverID); err != nil {
		_ = s.telemetry.RecordFailure(ctx, instruction.RideID, instruction.DriverID, instruction.Generation, "push_failed")
		observability.DriverOffersTotal.WithLabelValues("push_failed").Inc()
		return
	}
	_ = s.telemetry.RecordPushAccepted(ctx, instruction.RideID, instruction.DriverID, instruction.Generation)
	observability.DriverOffersTotal.WithLabelValues("push_accepted").Inc()
}
