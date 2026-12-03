package scripts

import goredis "github.com/redis/go-redis/v9"

var UpdateDriverCellScript = goredis.NewScript(`
local mappingKey = KEYS[1]
local newCellSetKey = KEYS[2]

local driverID = ARGV[1]
local newCell = ARGV[2]
local ttl = tonumber(ARGV[3])
local cellPrefix = ARGV[4]

-- Recovery may repair only the same fresh, accepted location snapshot.
if redis.call('HGET', KEYS[3], 'status') ~= 'ONLINE'
    or redis.call('HGET', KEYS[3], 'status_revision') ~= ARGV[7]
    or not redis.call('HGET', KEYS[3], 'location_session')
    or not redis.call('HGET', KEYS[3], 'location_seq')
    or tonumber(redis.call('HGET', KEYS[3], 'lat')) ~= tonumber(ARGV[5])
    or tonumber(redis.call('HGET', KEYS[3], 'lng')) ~= tonumber(ARGV[6])
    or not tonumber(redis.call('HGET', KEYS[3], 'location_updated_at'))
    or tonumber(redis.call('HGET', KEYS[3], 'location_updated_at')) < tonumber(redis.call('TIME')[1]) - tonumber(ARGV[8])
    or redis.call('EXISTS', KEYS[4]) == 0 then
    return {3, ''}
end

local oldCell = redis.call("GET", mappingKey)

-- New driver
if not oldCell then
    redis.call("SADD", newCellSetKey, driverID)
    redis.call("EXPIRE", newCellSetKey, ttl)

    redis.call("SET", mappingKey, newCell)

    return {2, ""}
end

-- Same cell
if oldCell == newCell then
    redis.call("SADD", newCellSetKey, driverID)
    redis.call("EXPIRE", newCellSetKey, ttl)

    return {0, oldCell}
end

-- Cell movement
local oldCellSetKey = cellPrefix .. oldCell

redis.call(
    "SREM",
    oldCellSetKey,
    driverID
)

redis.call(
    "SADD",
    newCellSetKey,
    driverID
)

redis.call(
    "EXPIRE",
    newCellSetKey,
    ttl
)

redis.call("SET", mappingKey, newCell)

return {1, oldCell}
`)

var RemoveDriverCellScript = goredis.NewScript(`
local mappingKey = KEYS[1]

local driverID = ARGV[1]
local cellPrefix = ARGV[2]

local currentCell = redis.call("GET", mappingKey)

if not currentCell then
    return {0, ""}
end

local cellSetKey = cellPrefix .. currentCell

redis.call(
    "SREM",
    cellSetKey,
    driverID
)

redis.call(
    "DEL",
    mappingKey
)

return {1, currentCell}
`)
