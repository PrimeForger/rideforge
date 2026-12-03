package redis

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/driver"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

type DriverCacheOptions struct {
	HeartbeatTTL time.Duration
	SessionTTL   time.Duration
}

type DriverCache struct {
	client  *Client
	options DriverCacheOptions
	sweep   spatialSweepState
}

func NewDriverCache(client *Client, options DriverCacheOptions) *DriverCache {
	return &DriverCache{
		client:  client,
		options: options,
	}
}

func (c *DriverCache) LoadDrivers(ctx context.Context, driverIDs []uuid.UUID) ([]*driver.Driver, error) {

	pipe := c.client.rdb.Pipeline()

	cmds := make([]*goredis.MapStringStringCmd, len(driverIDs))

	for i, id := range driverIDs {
		key := "driver:" + id.String()
		cmds[i] = pipe.HGetAll(ctx, key)
	}

	_, err := pipe.Exec(ctx)
	if err != nil {
		return nil, err
	}

	var drivers []*driver.Driver

	for i, cmd := range cmds {

		data := cmd.Val()
		if len(data) == 0 {
			continue
		}

		d, err := parseDriverFromRedis(driverIDs[i].String(), data)
		if err != nil {
			continue
		}

		if d.Rating == 0 {
			d.Rating = 5.0
		}

		if d.Lat == 0 && d.Lng == 0 {
			return nil, errors.New("invalid location")
		}

		drivers = append(drivers, d)
	}

	return drivers, nil
}

func parseDriverFromRedis(driverID string, data map[string]string) (*driver.Driver, error) {

	id, err := uuid.Parse(driverID)
	if err != nil {
		return nil, err
	}

	rating, _ := strconv.ParseFloat(data["rating"], 64)
	acceptance, _ := strconv.ParseFloat(data["acceptance_rate"], 64)
	cancellation, _ := strconv.ParseFloat(data["cancellation_rate"], 64)
	timeout, _ := strconv.ParseFloat(data["timeout_rate"], 64)
	completed, _ := strconv.Atoi(data["completed_rides"])

	var lastAssigned time.Time
	if ts, ok := data["last_assigned_at"]; ok && ts != "" {
		t, err := time.Parse(time.RFC3339, ts)
		if err == nil {
			lastAssigned = t
		}
	}

	lat, _ := strconv.ParseFloat(data["lat"], 64)
	lng, _ := strconv.ParseFloat(data["lng"], 64)

	return &driver.Driver{
		ID:               id,
		Status:           driver.Status(data["status"]),
		Rating:           rating,
		AcceptanceRate:   acceptance,
		CancellationRate: cancellation,
		TimeoutRate:      timeout,
		CompletedRides:   completed,
		LastAssignedAt:   lastAssigned,
		Lat:              lat,
		Lng:              lng,
	}, nil
}

func (c *DriverCache) MarkDriverOffered(
	ctx context.Context,
	rideID uuid.UUID,
	driverID uuid.UUID,
) error {

	key := "ride:" + rideID.String() + ":offered_drivers"

	return c.client.rdb.SAdd(ctx, key, driverID.String()).Err()
}

func (c *DriverCache) IsDriverOffered(
	ctx context.Context,
	rideID uuid.UUID,
	driverID uuid.UUID,
) (bool, error) {

	key := "ride:" + rideID.String() + ":offered_drivers"

	return c.client.rdb.SIsMember(ctx, key, driverID.String()).Result()
}

func (c *DriverCache) ClearOfferedDrivers(
	ctx context.Context,
	rideID uuid.UUID,
) error {

	key := "ride:" + rideID.String() + ":offered_drivers"
	return c.client.rdb.Del(ctx, key).Err()
}

func (c *DriverCache) GetOfferedDrivers(
	ctx context.Context,
	rideID uuid.UUID,
) (map[uuid.UUID]struct{}, error) {

	key := "ride:" + rideID.String() + ":offered_drivers"

	members, err := c.client.rdb.SMembers(ctx, key).Result()
	if err != nil {
		return nil, err
	}

	set := make(map[uuid.UUID]struct{})

	for _, m := range members {
		id, err := uuid.Parse(m)
		if err != nil {
			continue
		}
		set[id] = struct{}{}
	}

	return set, nil
}

func (c *DriverCache) MarkOfferAcked(
	ctx context.Context,
	rideID uuid.UUID,
	driverID uuid.UUID,
) error {
	key := "ride_offer_ack:" + rideID.String() + ":" + driverID.String()

	return c.client.GetRaw().Set(
		ctx,
		key,
		time.Now().Unix(),
		30*time.Minute,
	).Err()
}

func (c *DriverCache) IsOfferAcked(
	ctx context.Context,
	rideID uuid.UUID,
	driverID uuid.UUID,
) (bool, error) {
	key := "ride_offer_ack:" + rideID.String() + ":" + driverID.String()

	exists, err := c.client.GetRaw().Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}

	return exists == 1, nil
}

func (c *DriverCache) RefreshHeartbeat(
	ctx context.Context,
	driverID uuid.UUID,
) error {
	key := "driver:heartbeat:" + driverID.String()

	return c.client.GetRaw().Set(ctx, key, "1", c.options.HeartbeatTTL).Err()
}

func (c *DriverCache) GetOnlineDriverIDs(
	ctx context.Context,
) ([]uuid.UUID, error) {
	members, err := c.client.GetRaw().SMembers(ctx, "drivers:online").Result()
	if err != nil {
		return nil, err
	}

	ids := make([]uuid.UUID, 0, len(members))

	for _, raw := range members {
		id, err := uuid.Parse(raw)
		if err != nil {
			continue
		}
		ids = append(ids, id)
	}

	return ids, nil
}

func (c *DriverCache) HasHeartbeat(
	ctx context.Context,
	driverID uuid.UUID,
) (bool, error) {
	key := "driver:heartbeat:" + driverID.String()

	exists, err := c.client.GetRaw().Exists(ctx, key).Result()
	if err != nil {
		return false, err
	}

	return exists == 1, nil
}

func driverPushTokensKey(driverID uuid.UUID) string {
	return "driver:push_tokens:" + driverID.String()
}

func (c *DriverCache) AddPushToken(
	ctx context.Context,
	driverID uuid.UUID,
	token string,
) error {
	key := driverPushTokensKey(driverID)

	return c.client.GetRaw().SAdd(ctx, key, token).Err()
}

func (c *DriverCache) GetPushTokens(
	ctx context.Context,
	driverID uuid.UUID,
) ([]string, error) {
	key := driverPushTokensKey(driverID)

	return c.client.GetRaw().SMembers(ctx, key).Result()
}

func (c *DriverCache) UpdateDriverMetrics(
	ctx context.Context,
	driverID uuid.UUID,
	acceptanceRate float64,
	cancellationRate float64,
	timeoutRate float64,
	completedRides int64,
) error {
	key := "driver:" + driverID.String()

	return c.client.GetRaw().HSet(ctx, key, map[string]interface{}{
		"acceptance_rate":    acceptanceRate,
		"cancellation_rate":  cancellationRate,
		"timeout_rate":       timeoutRate,
		"completed_rides":    completedRides,
		"metrics_updated_at": time.Now().Unix(),
	}).Err()
}
