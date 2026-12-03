package redis

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type OfferDeliveryTelemetry struct {
	client *Client
	ttl    time.Duration
}

func NewOfferDeliveryTelemetry(client *Client, ttl time.Duration) *OfferDeliveryTelemetry {
	return &OfferDeliveryTelemetry{client: client, ttl: ttl}
}

func offerTelemetryKey(rideID, driverID uuid.UUID, generation int) string {
	return fmt.Sprintf("offer:delivery:%s:%s:%d", rideID, driverID, generation)
}

func (t *OfferDeliveryTelemetry) record(ctx context.Context, rideID, driverID uuid.UUID, generation int, field, value string, onlyOnce bool) (bool, error) {
	key := offerTelemetryKey(rideID, driverID, generation)
	pipe := t.client.GetRaw().TxPipeline()
	var inserted interface{ Val() bool }
	if onlyOnce {
		inserted = pipe.HSetNX(ctx, key, field, value)
	} else {
		pipe.HSet(ctx, key, field, value)
	}
	pipe.Expire(ctx, key, t.ttl)
	if _, err := pipe.Exec(ctx); err != nil {
		return false, fmt.Errorf("record offer delivery %s: %w", field, err)
	}
	if onlyOnce {
		return inserted.Val(), nil
	}
	return true, nil
}

func (t *OfferDeliveryTelemetry) RecordRoutingAttempt(ctx context.Context, rideID, driverID uuid.UUID, generation int) error {
	_, err := t.record(ctx, rideID, driverID, generation, "routing_at", time.Now().UTC().Format(time.RFC3339Nano), false)
	return err
}

func (t *OfferDeliveryTelemetry) RecordWebSocketWrite(ctx context.Context, rideID, driverID uuid.UUID, generation int) error {
	_, err := t.record(ctx, rideID, driverID, generation, "ws_sent_at", time.Now().UTC().Format(time.RFC3339Nano), false)
	return err
}

func (t *OfferDeliveryTelemetry) RecordPushAccepted(ctx context.Context, rideID, driverID uuid.UUID, generation int) error {
	_, err := t.record(ctx, rideID, driverID, generation, "push_accepted_at", time.Now().UTC().Format(time.RFC3339Nano), false)
	return err
}

func (t *OfferDeliveryTelemetry) RecordFailure(ctx context.Context, rideID, driverID uuid.UUID, generation int, reason string) error {
	_, err := t.record(ctx, rideID, driverID, generation, "last_failure", reason, false)
	return err
}

func (t *OfferDeliveryTelemetry) RecordClientAck(ctx context.Context, rideID, driverID uuid.UUID, generation int) (bool, error) {
	return t.record(ctx, rideID, driverID, generation, "client_acked_at", time.Now().UTC().Format(time.RFC3339Nano), true)
}
