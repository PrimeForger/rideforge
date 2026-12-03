package realtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

type OfferRouteInstruction struct {
	RideID     uuid.UUID `json:"ride_id"`
	DriverID   uuid.UUID `json:"driver_id"`
	SessionID  uuid.UUID `json:"session_id"`
	Generation int       `json:"matching_generation"`
}

func (i OfferRouteInstruction) valid() bool {
	return i.RideID != uuid.Nil && i.DriverID != uuid.Nil && i.SessionID != uuid.Nil && i.Generation > 0
}

func offerRouteChannel(instanceID uuid.UUID) string {
	return "offer:route:" + instanceID.String()
}

type OfferRouteBus struct {
	client *redis.Client
}

func NewOfferRouteBus(client *redis.Client) *OfferRouteBus {
	return &OfferRouteBus{client: client}
}

func (b *OfferRouteBus) Publish(ctx context.Context, instanceID uuid.UUID, instruction OfferRouteInstruction) (int64, error) {
	if instanceID == uuid.Nil || !instruction.valid() {
		return 0, errors.New("invalid offer route instruction")
	}
	payload, err := json.Marshal(instruction)
	if err != nil {
		return 0, fmt.Errorf("marshal offer route instruction: %w", err)
	}
	receivers, err := b.client.GetRaw().Publish(ctx, offerRouteChannel(instanceID), payload).Result()
	if err != nil {
		return 0, fmt.Errorf("publish offer route instruction: %w", err)
	}
	return receivers, nil
}

func (b *OfferRouteBus) Subscribe(ctx context.Context, instanceID uuid.UUID) (*goredis.PubSub, error) {
	if instanceID == uuid.Nil {
		return nil, errors.New("offer route instance ID is required")
	}
	pubsub := b.client.GetRaw().Subscribe(ctx, offerRouteChannel(instanceID))
	if _, err := pubsub.Receive(ctx); err != nil {
		_ = pubsub.Close()
		return nil, fmt.Errorf("subscribe to offer route: %w", err)
	}
	return pubsub, nil
}
