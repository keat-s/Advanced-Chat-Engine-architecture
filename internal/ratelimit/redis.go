package ratelimit

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisLimiter enforces the dual gate using a Redis Cluster. Both gates are
// evaluated inside a single Lua script so the check-and-increment is atomic
// under the 70k-writes/sec contention — no read-modify-write races between
// fleet nodes.
//
//   - Requests: a sliding-window LOG (sorted set of request timestamps).
//   - Tokens:   a sliding-window COUNTER bucketed by second (a hash), which
//     bounds memory to ~window-seconds entries while summing exact burn.
type RedisLimiter struct {
	rdb       redis.Cmdable
	allowSHA  string
	chargeSHA string
}

// allowScript checks the token gate (read-only sum) then the request gate
// (evict-count-add). Returns {allowed, reason}: reason 1=requests, 2=tokens.
const allowScript = `
local reqKey, tokKey = KEYS[1], KEYS[2]
local now      = tonumber(ARGV[1])
local window   = tonumber(ARGV[2])
local reqLimit = tonumber(ARGV[3])
local tokLimit = tonumber(ARGV[4])
local member   = ARGV[5]
local windowStart = now - window
local startSec    = math.floor(windowStart / 1000)

-- Token gate: sum live second-buckets, evicting expired ones.
local tokens = 0
local h = redis.call('HGETALL', tokKey)
for i = 1, #h, 2 do
  local sec = tonumber(h[i])
  if sec < startSec then
    redis.call('HDEL', tokKey, h[i])
  else
    tokens = tokens + tonumber(h[i + 1])
  end
end
if tokens >= tokLimit then
  return {0, 2}
end

-- Request gate: sliding-window log.
redis.call('ZREMRANGEBYSCORE', reqKey, 0, windowStart)
local count = redis.call('ZCARD', reqKey)
if count >= reqLimit then
  return {0, 1}
end
redis.call('ZADD', reqKey, now, member)
redis.call('PEXPIRE', reqKey, window)
return {1, 0}
`

// chargeScript adds token burn to the current second-bucket and refreshes TTL.
const chargeScript = `
local tokKey = KEYS[1]
local nowSec = ARGV[1]
local amount = tonumber(ARGV[2])
local window = tonumber(ARGV[3])
redis.call('HINCRBY', tokKey, nowSec, amount)
redis.call('PEXPIRE', tokKey, window)
return 1
`

// NewRedisLimiter loads the Lua scripts into the cluster and returns a limiter.
func NewRedisLimiter(ctx context.Context, rdb redis.Cmdable) (*RedisLimiter, error) {
	allowSHA, err := rdb.ScriptLoad(ctx, allowScript).Result()
	if err != nil {
		return nil, fmt.Errorf("load allow script: %w", err)
	}
	chargeSHA, err := rdb.ScriptLoad(ctx, chargeScript).Result()
	if err != nil {
		return nil, fmt.Errorf("load charge script: %w", err)
	}
	return &RedisLimiter{rdb: rdb, allowSHA: allowSHA, chargeSHA: chargeSHA}, nil
}

func (l *RedisLimiter) Allow(ctx context.Context, userID string, lim Limits) (Decision, error) {
	now := time.Now()
	member := strconv.FormatInt(now.UnixNano(), 10)
	res, err := l.rdb.EvalSha(ctx, l.allowSHA,
		[]string{reqKey(userID), tokKey(userID)},
		now.UnixMilli(), lim.Window.Milliseconds(), lim.Requests, lim.Tokens, member,
	).Result()
	if err != nil {
		return Decision{}, err
	}
	vals, ok := res.([]any)
	if !ok || len(vals) != 2 {
		return Decision{}, fmt.Errorf("unexpected allow result: %v", res)
	}
	allowed, _ := vals[0].(int64)
	reasonCode, _ := vals[1].(int64)
	if allowed == 1 {
		return Decision{Allowed: true}, nil
	}
	d := Decision{Allowed: false, RetryAfter: lim.Window}
	switch reasonCode {
	case 1:
		d.Reason = ReasonRequests
	case 2:
		d.Reason = ReasonTokens
	}
	return d, nil
}

func (l *RedisLimiter) ChargeTokens(ctx context.Context, userID string, lim Limits, tokens int) error {
	if tokens <= 0 {
		return nil
	}
	nowSec := strconv.FormatInt(time.Now().Unix(), 10)
	return l.rdb.EvalSha(ctx, l.chargeSHA,
		[]string{tokKey(userID)}, nowSec, tokens, lim.Window.Milliseconds(),
	).Err()
}

func reqKey(userID string) string { return "rl:req:" + userID }
func tokKey(userID string) string { return "rl:tok:" + userID }
