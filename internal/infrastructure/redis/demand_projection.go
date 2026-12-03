package redis

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

const demandRideRegistryKey = "demand:rides"

// Version comparisons happen in the same Redis script as membership changes.
// Tombstones outlive a reconciliation deadline so a paused older run cannot
// reintroduce a terminal ride after its newer projection has been applied.
var projectRideDemandScript = goredis.NewScript(`
local current = tonumber(redis.call('HGET', KEYS[1], 'version'))
local incoming = tonumber(ARGV[2])
if current and incoming < current then return 0 end
if current and incoming == current then
  local oldActive = redis.call('HGET', KEYS[1], 'active')
  local oldCell = redis.call('HGET', KEYS[1], 'cell')
  if oldActive ~= ARGV[4] or (ARGV[4] == '1' and oldCell ~= ARGV[3]) then
    return redis.error_reply('conflicting demand projection at equal version')
  end
end
local oldCell = redis.call('HGET', KEYS[1], 'cell')
local oldKey = oldCell and oldCell ~= '' and (ARGV[7] .. oldCell .. ARGV[8]) or nil
for _, key in ipairs({KEYS[3], KEYS[4]}) do
  local kind = redis.call('TYPE', key).ok
  if kind ~= 'none' and kind ~= 'set' then return redis.error_reply('demand registry has wrong type') end
end
if ARGV[4] == '1' then
  local kind = redis.call('TYPE', KEYS[2]).ok
  if kind ~= 'none' and kind ~= 'zset' then return redis.error_reply('demand cell has wrong type') end
end
if oldKey then
  local kind = redis.call('TYPE', oldKey).ok
  if kind ~= 'none' and kind ~= 'zset' then return redis.error_reply('old demand cell has wrong type') end
end
if oldCell and oldCell ~= '' and (oldCell ~= ARGV[3] or ARGV[4] == '0') then
  redis.call('ZREM', oldKey, ARGV[1])
  if redis.call('ZCARD', oldKey) == 0 then
    redis.call('DEL', oldKey)
    redis.call('SREM', KEYS[3], oldCell)
  end
end
if ARGV[4] == '1' then
  redis.call('ZADD', KEYS[2], ARGV[5], ARGV[1])
  redis.call('EXPIRE', KEYS[2], ARGV[6])
  redis.call('SADD', KEYS[3], ARGV[3])
  redis.call('SADD', KEYS[4], ARGV[1])
else
  redis.call('SREM', KEYS[4], ARGV[1])
end
redis.call('HSET', KEYS[1], 'version', ARGV[2], 'cell', ARGV[3], 'active', ARGV[4])
redis.call('EXPIRE', KEYS[1], ARGV[9])
return 1
`)

func (s *RedisDemandStore) ProjectRideDemand(ctx context.Context, rideID uuid.UUID, version int, cellID string, active bool) (bool, error) {
	if rideID == uuid.Nil || version < 0 || (active && cellID == "") {
		return false, fmt.Errorf("invalid demand projection")
	}
	activeArg := "0"
	if active {
		activeArg = "1"
	}
	ttl := int(s.options.DemandTTL.Seconds())
	if ttl < 1 {
		ttl = 1
	}
	result, err := projectRideDemandScript.Run(ctx, s.client.GetRaw(), []string{
		rideDemandKey(rideID), h3CellDemandKey(cellID), demandCellRegistryKey, demandRideRegistryKey,
	}, rideID.String(), version, cellID, activeArg, time.Now().Unix(), ttl,
		h3CellDemandPrefix, h3CellDemandSuffix, ttl*2).Int()
	if err != nil {
		return false, fmt.Errorf("project ride demand %s: %w", rideID, err)
	}
	return result == 1, nil
}

func (s *RedisDemandStore) ScanDemandRides(ctx context.Context, cursor uint64, count int64) ([]uuid.UUID, uint64, error) {
	if count < 1 {
		return nil, cursor, fmt.Errorf("invalid demand scan count")
	}
	raw, next, err := s.client.GetRaw().SScan(ctx, demandRideRegistryKey, cursor, "", count).Result()
	if err != nil {
		return nil, cursor, fmt.Errorf("scan demand rides: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(raw))
	for _, item := range raw {
		if id, parseErr := uuid.Parse(item); parseErr == nil {
			ids = append(ids, id)
		}
	}
	return ids, next, nil
}

var removeMissingRideScript = goredis.NewScript(`
local cell = redis.call('HGET', KEYS[1], 'cell')
local version = tonumber(redis.call('HGET', KEYS[1], 'version')) or 0
for _, key in ipairs({KEYS[2], KEYS[3]}) do
  local kind = redis.call('TYPE', key).ok
  if kind ~= 'none' and kind ~= 'set' then return redis.error_reply('demand registry has wrong type') end
end
if cell and cell ~= '' then
  local cellKey = ARGV[2] .. cell .. ARGV[3]
  local kind = redis.call('TYPE', cellKey).ok
  if kind ~= 'none' and kind ~= 'zset' then return redis.error_reply('demand cell has wrong type') end
  redis.call('ZREM', cellKey, ARGV[1])
  if redis.call('ZCARD', cellKey) == 0 then
    redis.call('DEL', cellKey)
    redis.call('SREM', KEYS[2], cell)
  end
end
redis.call('SREM', KEYS[3], ARGV[1])
redis.call('HSET', KEYS[1], 'version', version + 1, 'cell', '', 'active', '0')
redis.call('EXPIRE', KEYS[1], ARGV[4])
return 1
`)

func (s *RedisDemandStore) RemoveMissingRide(ctx context.Context, id uuid.UUID) error {
	ttl := int(s.options.DemandTTL.Seconds()) * 2
	if ttl < 2 {
		ttl = 2
	}
	if _, err := removeMissingRideScript.Run(ctx, s.client.GetRaw(), []string{
		rideDemandKey(id), demandCellRegistryKey, demandRideRegistryKey,
	}, id.String(), h3CellDemandPrefix, h3CellDemandSuffix, ttl).Result(); err != nil {
		return fmt.Errorf("remove missing ride demand %s: %w", id, err)
	}
	return nil
}
