package redis

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

var repairAcceptedSpatial = goredis.NewScript(`
local hash = KEYS[1]
if redis.call('HGET', hash, 'status') ~= 'ONLINE'
  or redis.call('HGET', hash, 'status_revision') ~= ARGV[5]
  or redis.call('HGET', hash, 'location_session') ~= ARGV[4]
  or redis.call('HGET', hash, 'location_seq') ~= ARGV[6]
  or tonumber(redis.call('HGET', hash, 'lat')) ~= tonumber(ARGV[2])
  or tonumber(redis.call('HGET', hash, 'lng')) ~= tonumber(ARGV[3])
  or redis.call('GET', KEYS[2]) ~= ARGV[4]
  or redis.call('EXISTS', KEYS[3]) == 0 then return 0 end
local updated = tonumber(redis.call('HGET', hash, 'location_updated_at'))
if not updated or updated < tonumber(redis.call('TIME')[1]) - tonumber(ARGV[8]) then return 0 end
local oldCell = redis.call('GET', KEYS[4])
local oldKey = oldCell and (ARGV[9] .. oldCell) or nil
for _, key in ipairs({KEYS[5], KEYS[6], KEYS[7]}) do
  local expected = key == KEYS[6] and 'zset' or 'set'
  local actual = redis.call('TYPE', key).ok
  if actual ~= 'none' and actual ~= expected then return redis.error_reply('spatial key has wrong type') end
end
if oldKey then
  local actual = redis.call('TYPE', oldKey).ok
  if actual ~= 'none' and actual ~= 'set' then return redis.error_reply('old spatial key has wrong type') end
end
if oldCell and oldCell ~= ARGV[7] then redis.call('SREM', oldKey, ARGV[1]) end
redis.call('SADD', KEYS[5], ARGV[1])
redis.call('EXPIRE', KEYS[5], ARGV[8])
redis.call('SET', KEYS[4], ARGV[7])
redis.call('GEOADD', KEYS[6], ARGV[3], ARGV[2], ARGV[1])
redis.call('SADD', KEYS[7], ARGV[1])
return 1
`)

func (c *DriverCache) ReadAcceptedLocation(ctx context.Context, id uuid.UUID) (ports.AcceptedLocation, bool, error) {
	data, err := c.client.GetRaw().HGetAll(ctx, "driver:"+id.String()).Result()
	if err != nil {
		return ports.AcceptedLocation{}, false, fmt.Errorf("read accepted location: %w", err)
	}
	if data["status"] != "ONLINE" || data["location_session"] == "" || data["location_seq"] == "" {
		return ports.AcceptedLocation{}, false, nil
	}
	lat, err1 := strconv.ParseFloat(data["lat"], 64)
	lng, err2 := strconv.ParseFloat(data["lng"], 64)
	seq, err3 := strconv.ParseInt(data["location_seq"], 10, 64)
	rev, err4 := strconv.ParseInt(data["status_revision"], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || seq < 1 ||
		math.IsNaN(lat) || math.IsInf(lat, 0) || math.IsNaN(lng) || math.IsInf(lng, 0) ||
		lat < -90 || lat > 90 || lng < -180 || lng > 180 {
		return ports.AcceptedLocation{}, false, nil
	}
	return ports.AcceptedLocation{Latitude: lat, Longitude: lng, Session: data["location_session"], Sequence: seq, StatusRevision: rev}, true, nil
}

func (c *DriverCache) RepairAcceptedLocation(ctx context.Context, id uuid.UUID, snapshot ports.AcceptedLocation, cell string) (bool, error) {
	if cell == "" || snapshot.Session == "" || snapshot.Sequence < 1 {
		return false, fmt.Errorf("invalid spatial repair snapshot")
	}
	freshness := 90
	if c.options.HeartbeatTTL > 0 {
		freshness = int((c.options.HeartbeatTTL * 3).Seconds())
	}
	result, err := repairAcceptedSpatial.Run(ctx, c.client.GetRaw(), []string{
		"driver:" + id.String(), driverLocationSessionKey(id), "driver:heartbeat:" + id.String(),
		driverH3CellKey(id), h3CellDriversKey(cell), driverGeoKey, "drivers:online",
	}, id.String(), snapshot.Latitude, snapshot.Longitude, snapshot.Session,
		snapshot.StatusRevision, snapshot.Sequence, cell, freshness, h3CellDriversPrefix).Int()
	if err != nil {
		return false, fmt.Errorf("repair accepted spatial state: %w", err)
	}
	return result == 1, nil
}

var pruneH3Member = goredis.NewScript(`
local id = ARGV[1]
local hash = ARGV[2] .. id
local updated = tonumber(redis.call('HGET', hash, 'location_updated_at'))
if redis.call('GET', ARGV[3] .. id) == ARGV[4]
  and redis.call('HGET', hash, 'status') == 'ONLINE'
  and redis.call('GET', ARGV[5] .. id) == redis.call('HGET', hash, 'location_session')
  and redis.call('EXISTS', ARGV[6] .. id) == 1
  and updated and updated >= tonumber(redis.call('TIME')[1]) - tonumber(ARGV[7]) then return 0 end
return redis.call('SREM', KEYS[1], id)
`)

var pruneGeoMember = goredis.NewScript(`
local id = ARGV[1]
local hash = ARGV[2] .. id
local updated = tonumber(redis.call('HGET', hash, 'location_updated_at'))
if redis.call('HGET', hash, 'status') == 'ONLINE'
  and redis.call('GET', ARGV[3] .. id) == redis.call('HGET', hash, 'location_session')
  and redis.call('EXISTS', ARGV[4] .. id) == 1
  and updated and updated >= tonumber(redis.call('TIME')[1]) - tonumber(ARGV[5]) then return 0 end
return redis.call('ZREM', KEYS[1], id)
`)

var pruneOnlineMember = goredis.NewScript(`
local id = ARGV[1]
local hash = ARGV[2] .. id
local updated = tonumber(redis.call('HGET', hash, 'location_updated_at'))
if redis.call('HGET', hash, 'status') == 'ONLINE'
  and redis.call('GET', ARGV[3] .. id) == redis.call('HGET', hash, 'location_session')
  and redis.call('EXISTS', ARGV[4] .. id) == 1
  and updated and updated >= tonumber(redis.call('TIME')[1]) - tonumber(ARGV[5]) then return 0 end
return redis.call('SREM', KEYS[1], id)
`)

// Sweep cursors are local progress hints. Conditional scripts make overlapping
// independent processes safe; a restart simply begins another scan at zero.
type spatialSweepState struct {
	mu           sync.Mutex
	keyCursor    uint64
	pendingKeys  []string
	cellKey      string
	memberCursor uint64
	geoCursor    uint64
	onlineCursor uint64
}

func (c *DriverCache) SweepSpatialPage(ctx context.Context, count int64) (int, error) {
	if count < 1 || count > 1000 {
		return 0, fmt.Errorf("invalid spatial sweep count")
	}
	state := &c.sweep
	state.mu.Lock()
	defer state.mu.Unlock()
	rdb := c.client.GetRaw()
	freshness := int((c.options.HeartbeatTTL * 3).Seconds())
	if freshness < 1 {
		freshness = 90
	}
	removed := 0
	if state.cellKey == "" && len(state.pendingKeys) == 0 {
		keys, next, err := rdb.Scan(ctx, state.keyCursor, h3CellDriversPrefix+"*", count).Result()
		if err != nil {
			return 0, fmt.Errorf("scan H3 cell keys: %w", err)
		}
		state.keyCursor = next
		state.pendingKeys = keys
	}
	if state.cellKey == "" && len(state.pendingKeys) > 0 {
		state.cellKey = state.pendingKeys[0]
		state.pendingKeys = state.pendingKeys[1:]
	}
	if state.cellKey != "" {
		members, next, err := rdb.SScan(ctx, state.cellKey, state.memberCursor, "", count).Result()
		if err != nil {
			return 0, fmt.Errorf("scan H3 members: %w", err)
		}
		cell := strings.TrimPrefix(state.cellKey, h3CellDriversPrefix)
		for _, id := range members {
			n, err := pruneH3Member.Run(ctx, rdb, []string{state.cellKey}, id, "driver:", driverH3CellPrefix,
				cell, "driver:location_session:", "driver:heartbeat:", freshness).Int()
			if err != nil {
				return removed, fmt.Errorf("prune H3 member: %w", err)
			}
			removed += n
		}
		state.memberCursor = next
		if next == 0 {
			state.cellKey = ""
		}
	}
	geoIDs, geoNext, err := rdb.ZScan(ctx, driverGeoKey, state.geoCursor, "", count).Result()
	if err != nil {
		return removed, fmt.Errorf("scan GEO members: %w", err)
	}
	for idx := 0; idx+1 < len(geoIDs); idx += 2 {
		n, err := pruneGeoMember.Run(ctx, rdb, []string{driverGeoKey}, geoIDs[idx], "driver:",
			"driver:location_session:", "driver:heartbeat:", freshness).Int()
		if err != nil {
			return removed, fmt.Errorf("prune GEO member: %w", err)
		}
		removed += n
	}
	state.geoCursor = geoNext
	onlineIDs, onlineNext, err := rdb.SScan(ctx, "drivers:online", state.onlineCursor, "", count).Result()
	if err != nil {
		return removed, fmt.Errorf("scan online members: %w", err)
	}
	for _, id := range onlineIDs {
		n, err := pruneOnlineMember.Run(ctx, rdb, []string{"drivers:online"}, id, "driver:",
			"driver:location_session:", "driver:heartbeat:", freshness).Int()
		if err != nil {
			return removed, fmt.Errorf("prune online member: %w", err)
		}
		removed += n
	}
	state.onlineCursor = onlineNext
	return removed, nil
}

var _ ports.SpatialRecoveryStore = (*DriverCache)(nil)
