package scripts

import goredis "github.com/redis/go-redis/v9"

var GetAndPruneCellDemandScript = goredis.NewScript(`
local cutoff = tonumber(ARGV[1])
if cutoff and cutoff > 0 then
  redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', cutoff)
end
return redis.call('ZCARD', KEYS[1])
`)
