package redis

import (
	"context"
	"crypto/sha256"
	"fmt"
	goredis "github.com/redis/go-redis/v9"
	"time"
)

// AbuseLimiter keeps only hashes of identity/network signals, never credentials.
type AbuseLimiter struct{ client goredis.UniversalClient }

func NewAbuseLimiter(client goredis.UniversalClient) *AbuseLimiter {
	return &AbuseLimiter{client: client}
}

var abuseLimitScript = goredis.NewScript(`
local n=redis.call('INCR',KEYS[1])
if n==1 then redis.call('PEXPIRE',KEYS[1],ARGV[1]) end
return n
`)

func (l *AbuseLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	digest := sha256.Sum256([]byte(key))
	n, err := abuseLimitScript.Run(ctx, l.client, []string{fmt.Sprintf("rf:abuse:v1:%x", digest)}, window.Milliseconds()).Int64()
	return err == nil && n <= int64(limit), err
}
