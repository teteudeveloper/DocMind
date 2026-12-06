// Package valkey holds the Valkey (or Redis) adapters: Cache and RateLimiter.
//
// Every key starts with the tenant id, so a tenant never reads or counts the keys of another
// one. A failure of the server is not a failure of the request: the cache treats it as a miss
// and drops the write; the rate limiter lets the request pass ("fail open") and logs a warning.
package valkey

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"docmind/server/internal/domain"
	"docmind/server/internal/ports"
)

// Client is a shared connection pool.
type Client struct {
	rdb *redis.Client
}

// Connect parses a redis:// URL. The connection opens on the first command.
func Connect(url string) (*Client, error) {
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	return &Client{rdb: redis.NewClient(opts)}, nil
}

func (c *Client) Ping(ctx context.Context) error { return c.rdb.Ping(ctx).Err() }
func (c *Client) Close() error                   { return c.rdb.Close() }
func (c *Client) Cache() *Cache                  { return &Cache{rdb: c.rdb} }
func (c *Client) RateLimiter() *RateLimiter {
	return &RateLimiter{rdb: c.rdb, bucket: redis.NewScript(bucketScript)}
}

// ---------------------------------------------------------------- cache

type Cache struct {
	rdb *redis.Client
}

var _ ports.Cache = (*Cache)(nil)

func cacheKey(tc ports.TC, key string) string { return tc.TenantID.String() + "/" + key }

func (c *Cache) Get(ctx context.Context, tc ports.TC, key string) ([]byte, bool) {
	value, err := c.rdb.Get(ctx, cacheKey(tc, key)).Bytes()
	if err == redis.Nil {
		return nil, false
	}
	if err != nil {
		slog.Warn("cache read failed; treated as a miss", "err", err)
		return nil, false
	}
	return value, true
}

func (c *Cache) Set(ctx context.Context, tc ports.TC, key string, value []byte, ttl time.Duration) {
	if ttl < time.Second {
		ttl = time.Second
	}
	if err := c.rdb.Set(ctx, cacheKey(tc, key), value, ttl).Err(); err != nil {
		slog.Warn("cache write failed; the value is not cached", "err", err)
	}
}

func globEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`*?[]\`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (c *Cache) DeletePrefix(ctx context.Context, tc ports.TC, prefix string) int {
	pattern := globEscape(cacheKey(tc, prefix)) + "*"
	deleted := 0
	batch := make([]string, 0, 500)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		n, err := c.rdb.Unlink(ctx, batch...).Result()
		deleted += int(n)
		batch = batch[:0]
		return err
	}
	iter := c.rdb.Scan(ctx, 0, pattern, 500).Iterator()
	for iter.Next(ctx) {
		batch = append(batch, iter.Val())
		if len(batch) >= 500 {
			if err := flush(); err != nil {
				slog.Warn("cache delete failed", "err", err)
				return deleted
			}
		}
	}
	err := iter.Err()
	if err == nil {
		err = flush()
	}
	if err != nil {
		slog.Warn("cache delete failed", "err", err)
	}
	return deleted
}

// ---------------------------------------------------------------- rate limiter

// KEYS[1] bucket; ARGV: capacity, refill per second, cost. Returns {allowed, tokens, retry}.
// The time comes from the server, so processes with different clocks share one bucket.
const bucketScript = `
local capacity = tonumber(ARGV[1])
local refill = tonumber(ARGV[2])
local cost = tonumber(ARGV[3])
local t = redis.call('TIME')
local now = tonumber(t[1]) + tonumber(t[2]) / 1000000
local data = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local tokens = tonumber(data[1])
local ts = tonumber(data[2])
if tokens == nil then
  tokens = capacity
  ts = now
end
tokens = math.min(capacity, tokens + math.max(now - ts, 0) * refill)
local allowed = 0
local retry = 0
if tokens >= cost then
  tokens = tokens - cost
  allowed = 1
else
  retry = (cost - tokens) / refill
end
redis.call('HSET', KEYS[1], 'tokens', tostring(tokens), 'ts', tostring(now))
redis.call('EXPIRE', KEYS[1], math.ceil(capacity / refill) + 1)
return {allowed, tostring(tokens), tostring(retry)}
`

const daySeconds = 2 * 24 * time.Hour // a counter outlives its UTC day, then expires

type RateLimiter struct {
	rdb    *redis.Client
	bucket *redis.Script
}

var _ ports.RateLimiter = (*RateLimiter)(nil)

func (r *RateLimiter) Take(ctx context.Context, tenantID domain.ID, key string, capacity int, refillPerSecond float64, cost int) (ports.RateDecision, error) {
	res, err := r.bucket.Run(ctx, r.rdb, []string{"rl:" + tenantID.String() + "/" + key}, capacity, refillPerSecond, cost).Slice()
	if err != nil || len(res) != 3 {
		slog.Warn("rate limiter unavailable; the request passes", "err", err)
		return ports.RateDecision{Allowed: true, Remaining: float64(capacity)}, nil
	}
	allowed, _ := res[0].(int64)
	remaining, _ := strconv.ParseFloat(toString(res[1]), 64)
	retry, _ := strconv.ParseFloat(toString(res[2]), 64)
	return ports.RateDecision{Allowed: allowed == 1, Remaining: remaining, RetryAfterSeconds: retry}, nil
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	case int64:
		return strconv.FormatInt(x, 10)
	}
	return ""
}

func (r *RateLimiter) CountDay(ctx context.Context, tenantID domain.ID, key string, increment bool) (int, error) {
	slot := "rld:" + tenantID.String() + "/" + key + ":" + time.Now().UTC().Format("20060102")
	if increment {
		var incr *redis.IntCmd
		_, err := r.rdb.TxPipelined(ctx, func(p redis.Pipeliner) error {
			incr = p.Incr(ctx, slot)
			p.Expire(ctx, slot, daySeconds)
			return nil
		})
		if err != nil {
			slog.Warn("rate limiter unavailable; the count is 0", "err", err)
			return 0, nil
		}
		return int(incr.Val()), nil
	}
	n, err := r.rdb.Get(ctx, slot).Int()
	if err == redis.Nil {
		return 0, nil
	}
	if err != nil {
		slog.Warn("rate limiter unavailable; the count is 0", "err", err)
		return 0, nil
	}
	return n, nil
}
