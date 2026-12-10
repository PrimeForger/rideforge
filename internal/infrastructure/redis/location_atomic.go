package redis

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"strings"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

type LocationUpdateStatus int

var (
	ErrLocationStorageUnavailable = errors.New("location storage unavailable")
	ErrLocationConsistency        = errors.New("location Redis consistency failure")
)

const (
	LocationAccepted LocationUpdateStatus = iota + 1
	LocationDuplicate
	LocationStale
	LocationObsoleteSession
	LocationIneligible
)

// All keys share one standalone Redis instance. This script is not Redis Cluster
// compatible; the old cell key is derived from the mapping inside Redis.
var applyDriverLocation = goredis.NewScript(`
local session = redis.call('GET', KEYS[1])
if session ~= ARGV[1] then return 4 end
local status = redis.call('HGET', KEYS[2], 'status')
if status ~= 'ONLINE' and status ~= 'BUSY' then return 5 end
local oldSession = redis.call('HGET', KEYS[2], 'location_session')
local oldSeq = redis.call('HGET', KEYS[2], 'location_seq')
if oldSession == ARGV[1] and oldSeq then
  if tonumber(ARGV[2]) == tonumber(oldSeq) then return 2 end
  if tonumber(ARGV[2]) < tonumber(oldSeq) then return 3 end
end
local oldCell = redis.call('GET', KEYS[4])
local oldCellKey = oldCell and (ARGV[11] .. oldCell) or nil
-- Redis scripts are atomic to other clients but do not roll back on error.
-- Validate key types before making any mutation.
if redis.call('TYPE', KEYS[3]).ok ~= 'none' and redis.call('TYPE', KEYS[3]).ok ~= 'zset' then return redis.error_reply('GEO key has wrong type') end
if redis.call('TYPE', KEYS[5]).ok ~= 'none' and redis.call('TYPE', KEYS[5]).ok ~= 'string' then return redis.error_reply('heartbeat key has wrong type') end
if redis.call('TYPE', KEYS[7]).ok ~= 'none' and redis.call('TYPE', KEYS[7]).ok ~= 'set' then return redis.error_reply('online key has wrong type') end
if ARGV[9] ~= '' and redis.call('TYPE', KEYS[6]).ok ~= 'none' and redis.call('TYPE', KEYS[6]).ok ~= 'set' then return redis.error_reply('cell key has wrong type') end
if oldCellKey and redis.call('TYPE', oldCellKey).ok ~= 'none' and redis.call('TYPE', oldCellKey).ok ~= 'set' then return redis.error_reply('old cell key has wrong type') end
if oldCell and (status == 'BUSY' or oldCell ~= ARGV[9]) then redis.call('SREM', oldCellKey, ARGV[3]) end
if status == 'ONLINE' then
redis.call('GEOADD', KEYS[3], ARGV[5], ARGV[4], ARGV[3])
if ARGV[9] ~= '' then
  redis.call('SADD', KEYS[6], ARGV[3])
  redis.call('EXPIRE', KEYS[6], ARGV[10])
  redis.call('SET', KEYS[4], ARGV[9])
else
  redis.call('DEL', KEYS[4])
end
else
  redis.call('ZREM', KEYS[3], ARGV[3])
  redis.call('DEL', KEYS[4])
  redis.call('SREM', KEYS[7], ARGV[3])
end
local now = redis.call('TIME')[1]
redis.call('HSET', KEYS[2], 'lat', ARGV[4], 'lng', ARGV[5],
  'accuracy', ARGV[6], 'speed', ARGV[7], 'bearing', ARGV[8],
  'seq', ARGV[2], 'location_seq', ARGV[2], 'location_session', ARGV[1],
  'updated_at', now, 'location_updated_at', now)
redis.call('SET', KEYS[5], '1', 'EX', ARGV[12])
if status == 'ONLINE' then redis.call('SADD', KEYS[7], ARGV[3]) end
redis.call('PEXPIRE', KEYS[1], ARGV[13])
return 1
`)

func (c *DriverCache) ApplyLocation(ctx context.Context, driverID uuid.UUID, session DriverSession, seq int64, lat, lng, accuracy, speed, bearing float64, cell string, cellTTLSeconds int) (LocationUpdateStatus, error) {
	if driverID == uuid.Nil || session.InstanceID == uuid.Nil || session.SessionID == uuid.Nil || seq <= 0 || seq > 9007199254740991 || cellTTLSeconds <= 0 || c.options.HeartbeatTTL <= 0 || c.options.SessionTTL <= 0 {
		return 0, errors.New("invalid location mutation arguments")
	}
	if math.IsNaN(lat) || math.IsInf(lat, 0) || lat < -90 || lat > 90 || math.IsNaN(lng) || math.IsInf(lng, 0) || lng < -180 || lng > 180 || math.IsNaN(accuracy) || math.IsInf(accuracy, 0) || math.IsNaN(speed) || math.IsInf(speed, 0) || math.IsNaN(bearing) || math.IsInf(bearing, 0) {
		return 0, errors.New("invalid location numeric metadata")
	}
	raw, err := applyDriverLocation.Run(ctx, c.client.GetRaw(), []string{
		driverLocationSessionKey(driverID), "driver:" + driverID.String(), driverGeoKey,
		driverH3CellKey(driverID), "driver:heartbeat:" + driverID.String(), h3CellDriversKey(cell), "drivers:online",
	}, session.encoded(), seq, driverID.String(), lat, lng, accuracy, speed, bearing,
		cell, cellTTLSeconds, h3CellDriversPrefix,
		int(c.options.HeartbeatTTL.Seconds()), c.options.SessionTTL.Milliseconds()).Int()
	if err != nil {
		var networkError net.Error
		if errors.As(err, &networkError) || errors.Is(err, context.DeadlineExceeded) {
			return 0, fmt.Errorf("%w: %v", ErrLocationStorageUnavailable, err)
		}
		if strings.Contains(err.Error(), "wrong type") || strings.Contains(err.Error(), "WRONGTYPE") {
			return 0, fmt.Errorf("%w: %v", ErrLocationConsistency, err)
		}
		return 0, fmt.Errorf("apply driver location: %w", err)
	}
	status := LocationUpdateStatus(raw)
	if status < LocationAccepted || status > LocationIneligible {
		return 0, fmt.Errorf("unknown location mutation result %d", raw)
	}
	return status, nil
}

var applyDriverStatus = goredis.NewScript(`
local current = redis.call('HGET', KEYS[1], 'status_revision')
if current and tonumber(ARGV[3]) < tonumber(current) then return 0 end
if current and tonumber(ARGV[3]) == tonumber(current)
  and redis.call('HGET', KEYS[1], 'status') == ARGV[2] then return 0 end
local oldCell = redis.call('GET', KEYS[2])
local oldCellKey = oldCell and (ARGV[4] .. oldCell) or nil
-- A Redis script does not roll back earlier writes when a later command fails.
if redis.call('TYPE', KEYS[3]).ok ~= 'none' and redis.call('TYPE', KEYS[3]).ok ~= 'zset' then return redis.error_reply('GEO key has wrong type') end
if redis.call('TYPE', KEYS[4]).ok ~= 'none' and redis.call('TYPE', KEYS[4]).ok ~= 'set' then return redis.error_reply('online key has wrong type') end
if oldCellKey and redis.call('TYPE', oldCellKey).ok ~= 'none' and redis.call('TYPE', oldCellKey).ok ~= 'set' then return redis.error_reply('old cell key has wrong type') end
if oldCell then redis.call('SREM', ARGV[4] .. oldCell, ARGV[1]) end
redis.call('DEL', KEYS[2])
redis.call('ZREM', KEYS[3], ARGV[1])
redis.call('DEL', KEYS[5])
redis.call('SREM', KEYS[4], ARGV[1])
redis.call('HSET', KEYS[1], 'status', ARGV[2], 'status_revision', ARGV[3], 'updated_at', ARGV[5])
return 1
`)

// ApplyStatus projects a PostgreSQL status revision. Older events cannot
// restore Redis supply after a newer transition has been projected.
func (c *DriverCache) ApplyStatus(ctx context.Context, driverID uuid.UUID, status string, revision int64) (bool, error) {
	if driverID == uuid.Nil || (status != "ONLINE" && status != "BUSY" && status != "OFFLINE" && status != "RESERVED") || revision < 0 {
		return false, errors.New("invalid driver status projection")
	}
	result, err := applyDriverStatus.Run(ctx, c.client.GetRaw(), []string{
		"driver:" + driverID.String(), driverH3CellKey(driverID), driverGeoKey,
		"drivers:online", "driver:heartbeat:" + driverID.String(),
	}, driverID.String(), status, revision, h3CellDriversPrefix, time.Now().Unix()).Int()
	if err != nil {
		return false, fmt.Errorf("apply driver status: %w", err)
	}
	return result == 1, nil
}

// EnsureOnline preserves an already projected revision and does not synthesize
// a GPS position. Recovery can proceed only if this PG snapshot is still current.
func (c *DriverCache) EnsureOnline(ctx context.Context, driverID uuid.UUID, revision int64) (bool, error) {
	applied, err := c.ApplyStatus(ctx, driverID, "ONLINE", revision)
	if err != nil || applied {
		return applied, err
	}
	values, err := c.client.GetRaw().HMGet(ctx, "driver:"+driverID.String(), "status", "status_revision").Result()
	if err != nil {
		return false, err
	}
	return len(values) == 2 && values[0] == "ONLINE" && values[1] == fmt.Sprint(revision), nil
}
