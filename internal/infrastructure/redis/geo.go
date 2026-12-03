package redis

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/ashadashraf/ride-hail-app/internal/ports"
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

func (g *GeoService) FindNearbyDriversWithDistance(
	ctx context.Context,
	lat, lng float64,
	radiusKm float64,
	limit int,
) ([]ports.NearbyDriver, error) {

	rdb := g.client.GetRaw()

	results, err := rdb.GeoSearchLocation(
		ctx,
		driverGeoKey,
		&redis.GeoSearchLocationQuery{
			GeoSearchQuery: redis.GeoSearchQuery{
				Longitude:  lng,
				Latitude:   lat,
				Radius:     radiusKm,
				RadiusUnit: "km",
				Sort:       "ASC",
				Count:      limit,
			},
			WithDist: true,
		},
	).Result()

	if err != nil {
		return nil, err
	}

	var drivers []ports.NearbyDriver
	pipe := rdb.Pipeline()
	type projection struct {
		id              uuid.UUID
		distance        float64
		status          *redis.StringCmd
		updated         *redis.StringCmd
		acceptedSession *redis.StringCmd
		currentSession  *redis.StringCmd
		heartbeat       *redis.IntCmd
	}
	projections := make([]projection, 0, len(results))

	for _, res := range results {

		id, err := uuid.Parse(res.Name)
		if err != nil {
			continue
		}

		key := "driver:" + id.String()
		projections = append(projections, projection{
			id: id, distance: res.Dist,
			status:          pipe.HGet(ctx, key, "status"),
			updated:         pipe.HGet(ctx, key, "location_updated_at"),
			acceptedSession: pipe.HGet(ctx, key, "location_session"),
			currentSession:  pipe.Get(ctx, driverLocationSessionKey(id)),
			heartbeat:       pipe.Exists(ctx, "driver:heartbeat:"+id.String()),
		})
	}
	if len(projections) > 0 {
		if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
			return nil, err
		}
	}
	cutoff := time.Now().Add(-g.freshness).Unix()
	for _, projection := range projections {
		for _, cmdErr := range []error{projection.status.Err(), projection.updated.Err(), projection.acceptedSession.Err(), projection.currentSession.Err(), projection.heartbeat.Err()} {
			if cmdErr != nil && !errors.Is(cmdErr, redis.Nil) {
				return nil, cmdErr
			}
		}
		updated, err := strconv.ParseInt(projection.updated.Val(), 10, 64)
		if err != nil || updated < cutoff || projection.status.Val() != "ONLINE" || projection.heartbeat.Val() != 1 ||
			projection.acceptedSession.Val() == "" || projection.acceptedSession.Val() != projection.currentSession.Val() {
			continue
		}
		drivers = append(drivers, ports.NearbyDriver{ID: projection.id, Distance: projection.distance})
	}

	return drivers, nil
}

func (g *GeoService) RemoveDriver(
	ctx context.Context,
	driverID uuid.UUID,
) error {

	rdb := g.client.GetRaw()

	return rdb.ZRem(ctx, driverGeoKey, driverID.String()).Err()
}

func (g *GeoService) NearestDrivers(
	ctx context.Context,
	lat float64,
	lng float64,
	radiusKm float64,
	driverIDs []uuid.UUID,
) ([]uuid.UUID, error) {
	if len(driverIDs) == 0 {
		return nil, nil
	}

	nearby, err := g.FindNearbyDriversWithDistance(ctx, lat, lng, radiusKm, 0)
	if err != nil {
		return nil, err
	}

	allowedSet := make(map[uuid.UUID]struct{}, len(driverIDs))
	for _, id := range driverIDs {
		allowedSet[id] = struct{}{}
	}

	var result []uuid.UUID
	for _, n := range nearby {
		if _, ok := allowedSet[n.ID]; ok {
			result = append(result, n.ID)
		}
	}

	return result, nil
}
