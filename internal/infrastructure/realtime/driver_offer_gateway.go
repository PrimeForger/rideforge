package realtime

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type DriverOfferGateway struct {
	registry  *redis.DriverSessionRegistry
	bus       *OfferRouteBus
	offers    ports.OfferDeliveryReader
	telemetry ports.OfferDeliveryTelemetry
	push      ports.PushNotifier
}

func NewDriverOfferGateway(
	registry *redis.DriverSessionRegistry,
	bus *OfferRouteBus,
	offers ports.OfferDeliveryReader,
	telemetry ports.OfferDeliveryTelemetry,
	push ports.PushNotifier,
) *DriverOfferGateway {
	return &DriverOfferGateway{registry: registry, bus: bus, offers: offers, telemetry: telemetry, push: push}
}

func (g *DriverOfferGateway) SendOffer(ctx context.Context, rideID, driverID uuid.UUID) error {
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	offer, err := g.offers.GetEligible(ctx, rideID, driverID)
	if err != nil {
		return fmt.Errorf("check offer before routing: %w", err)
	}
	if offer == nil {
		observability.DriverOffersTotal.WithLabelValues("stale_suppressed").Inc()
		return nil
	}
	session, err := g.registry.Lookup(ctx, driverID)
	if err == nil && session != nil {
		receivers, publishErr := g.bus.Publish(ctx, session.InstanceID, OfferRouteInstruction{
			RideID: rideID, DriverID: driverID, SessionID: session.SessionID, Generation: offer.Generation,
		})
		if publishErr == nil && receivers > 0 {
			_ = g.telemetry.RecordRoutingAttempt(ctx, rideID, driverID, offer.Generation)
			observability.DriverOffersTotal.WithLabelValues("routed").Inc()
			observability.DispatchOfferDurationSeconds.WithLabelValues("routed").Observe(time.Since(started).Seconds())
			return nil // only a routing attempt, never proof of socket/device delivery
		}
		if publishErr != nil {
			err = publishErr
		} else {
			err = errors.New("offer route has no active subscriber")
		}
	}
	if err != nil {
		_ = g.telemetry.RecordFailure(ctx, rideID, driverID, offer.Generation, "route_failed")
	}
	if pushErr := g.push.SendRideOffer(ctx, rideID, driverID); pushErr != nil {
		observability.DriverOffersTotal.WithLabelValues("push_failed").Inc()
		_ = g.telemetry.RecordFailure(ctx, rideID, driverID, offer.Generation, "push_failed")
		return fmt.Errorf("offer not routed and push unavailable: %w", pushErr)
	}
	_ = g.telemetry.RecordPushAccepted(ctx, rideID, driverID, offer.Generation)
	observability.DriverOffersTotal.WithLabelValues("push_accepted").Inc()
	observability.DispatchOfferDurationSeconds.WithLabelValues("push_accepted").Observe(time.Since(started).Seconds())
	return nil
}
