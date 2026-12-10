package redis

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/google/uuid"
)

const driverGeoKey = "drivers:geo"

type GeoService struct {
	client    *Client
	freshness time.Duration
}

func NewGeoService(client *Client, freshness ...time.Duration) *GeoService {
	window := 90 * time.Second
	if len(freshness) > 0 && freshness[0] > 0 {
		window = freshness[0]
	}
	return &GeoService{client: client, freshness: window}
}

func (g *GeoService) UpdateDriverLocation(
	ctx context.Context,
	driverID uuid.UUID,
	lat, lng float64,
	statusRevision int64,
) (bool, error) {
	result, err := restoreGeoPosition.Run(ctx, g.client.GetRaw(), []string{
		"driver:" + driverID.String(), "driver:heartbeat:" + driverID.String(), driverGeoKey,
	}, driverID.String(), lat, lng, statusRevision, int(g.freshness.Seconds())).Int()
	if err != nil {
		return false, err
	}
	return result == 1, nil
}

var restoreGeoPosition = redis.NewScript(`
if redis.call('HGET', KEYS[1], 'status') ~= 'ONLINE'
  or redis.call('HGET', KEYS[1], 'status_revision') ~= ARGV[4]
  or not redis.call('HGET', KEYS[1], 'location_session')
  or not redis.call('HGET', KEYS[1], 'location_seq')
  or tonumber(redis.call('HGET', KEYS[1], 'lat')) ~= tonumber(ARGV[2])
  or tonumber(redis.call('HGET', KEYS[1], 'lng')) ~= tonumber(ARGV[3])
  or not tonumber(redis.call('HGET', KEYS[1], 'location_updated_at'))
  or tonumber(redis.call('HGET', KEYS[1], 'location_updated_at')) < tonumber(redis.call('TIME')[1]) - tonumber(ARGV[5])
  or redis.call('EXISTS', KEYS[2]) == 0 then return 0 end
redis.call('GEOADD', KEYS[3], ARGV[3], ARGV[2], ARGV[1])
return 1
`)

func (g *GeoService) RemoveDriver(
	ctx context.Context,
	driverID uuid.UUID,
) error {

	rdb := g.client.GetRaw()

	return rdb.ZRem(ctx, driverGeoKey, driverID.String()).Err()
}
