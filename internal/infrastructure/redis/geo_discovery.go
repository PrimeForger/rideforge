package redis

import (
	"context"
	"fmt"
	"sort"
	"strconv"

	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

// NearbyDriverIDs returns a bounded nearest prefix, including stale members.
// COUNT bounds returned members, not Redis server-side geographical work.
func (g *GeoService) NearbyDriverIDs(ctx context.Context, lat, lng, radiusKm float64, limit int) ([]string, error) {
	if limit < 1 || limit > 2000 {
		return nil, fmt.Errorf("GEO retrieval limit must be 1..2000")
	}
	return g.client.GetRaw().GeoSearch(ctx, driverGeoKey, &goredis.GeoSearchQuery{Longitude: lng, Latitude: lat, Radius: radiusKm, RadiusUnit: "km", Sort: "ASC", Count: limit}).Result()
}

// Accepted hashes are read atomically with current session and heartbeat. Work
// is proportional only to the bounded IDs supplied, never a whole-radius scan.
var validateNearbyIDs = goredis.NewScript(`
local now=tonumber(redis.call('TIME')[1])
local out={}
local radians=math.pi/180
local originLat=tonumber(ARGV[1])*radians
local originLng=tonumber(ARGV[2])*radians
local radius=tonumber(ARGV[3])
for i=5,#ARGV do
 local id=ARGV[i]
 local h='driver:'..id
 local p=redis.call('HMGET',h,'status','location_updated_at','location_session','location_seq','lat','lng')
 local updated=tonumber(p[2])
 local seq=tonumber(p[4])
 local lat=tonumber(p[5])
 local lng=tonumber(p[6])
 if p[1]=='ONLINE' and updated and updated>=now-tonumber(ARGV[4])
  and p[3] and p[3]~='' and seq and seq>0 and lat and lng
  and lat>=-90 and lat<=90 and lng>=-180 and lng<=180
  and redis.call('GET','driver:location_session:'..id)==p[3]
  and redis.call('EXISTS','driver:heartbeat:'..id)==1 then
  local dlat=lat*radians-originLat
  local dlng=lng*radians-originLng
  local a=math.sin(dlat/2)^2+math.cos(originLat)*math.cos(lat*radians)*math.sin(dlng/2)^2
  local distance=2*6372.797560856*math.asin(math.sqrt(math.min(1,math.max(0,a))))
  if distance<=radius then
   table.insert(out,id)
   table.insert(out,tostring(distance))
  end
 end
end
return out
`)

func (g *GeoService) validatedNearby(ctx context.Context, lat, lng, radius float64, ids []uuid.UUID) ([]ports.NearbyDriver, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	if len(ids) > 2000 {
		return nil, fmt.Errorf("refinement exceeds 2000 IDs")
	}
	args := []any{lat, lng, radius, int(g.freshness.Seconds())}
	seen := map[uuid.UUID]struct{}{}
	for _, id := range ids {
		if id == uuid.Nil {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		args = append(args, id.String())
	}
	raw, err := validateNearbyIDs.Run(ctx, g.client.GetRaw(), nil, args...).StringSlice()
	if err != nil {
		return nil, fmt.Errorf("validate bounded locations: %w", err)
	}
	if len(raw)%2 != 0 {
		return nil, fmt.Errorf("invalid location validation response")
	}
	result := make([]ports.NearbyDriver, 0, len(raw)/2)
	for i := 0; i < len(raw); i += 2 {
		id, err := uuid.Parse(raw[i])
		if err != nil {
			return nil, fmt.Errorf("invalid validated driver: %w", err)
		}
		distance, err := strconv.ParseFloat(raw[i+1], 64)
		if err != nil {
			return nil, fmt.Errorf("invalid validated distance: %w", err)
		}
		result = append(result, ports.NearbyDriver{ID: id, Distance: distance})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Distance == result[j].Distance {
			return result[i].ID.String() < result[j].ID.String()
		}
		return result[i].Distance < result[j].Distance
	})
	return result, nil
}
func (g *GeoService) NearestDrivers(ctx context.Context, lat, lng, radius float64, ids []uuid.UUID) ([]uuid.UUID, error) {
	nearby, err := g.validatedNearby(ctx, lat, lng, radius, ids)
	if err != nil {
		return nil, err
	}
	result := make([]uuid.UUID, 0, len(nearby))
	for _, n := range nearby {
		result = append(result, n.ID)
	}
	return result, nil
}
func (g *GeoService) FindNearbyDriversWithDistance(ctx context.Context, lat, lng, radius float64, limit int) ([]ports.NearbyDriver, error) {
	if limit == 0 {
		limit = 200
	}
	members, err := g.NearbyDriverIDs(ctx, lat, lng, radius, limit)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(members))
	for _, member := range members {
		if id, err := uuid.Parse(member); err == nil {
			ids = append(ids, id)
		}
	}
	return g.validatedNearby(ctx, lat, lng, radius, ids)
}
