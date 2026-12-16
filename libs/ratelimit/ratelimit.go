// Package ratelimit implements atomic Redis-backed rate limiting using a Lua script
// and the rl:{route}:{subject} key convention from docs/PRD-engineering.md section 8.
package ratelimit

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

// Decision describes whether a request is permitted under the active rate limit window.
type Decision struct {
	Allowed    bool
	Limit      int
	Remaining  int
	RetryAfter time.Duration
}

// Limiter checks and consumes one token/count for a rate-limit key.
type Limiter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (Decision, error)
}

// Key formats a canonical Redis rate-limit key matching PRD-engineering.md section 8.
func Key(route, subject string) string {
	return "rl:" + route + ":" + subject
}

// fixedWindowScript increments a key atomically and attaches a millisecond expiry on first write
// (self-healing if an existing key somehow lost its TTL). Returns {currentCount, ttlMs}.
var fixedWindowScript = redis.NewScript(`
local current = redis.call("INCR", KEYS[1])
if current == 1 then
	redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
local pttl = redis.call("PTTL", KEYS[1])
if pttl < 0 then
	redis.call("PEXPIRE", KEYS[1], ARGV[1])
	pttl = tonumber(ARGV[1])
end
return {current, pttl}
`)

// RedisLimiter enforces fixed-window rate limits in Redis via an atomic Lua script.
type RedisLimiter struct {
	client redis.Scripter
	prefix string
}

// NewRedisLimiter constructs a RedisLimiter using client (e.g. *redis.Client).
func NewRedisLimiter(client redis.Scripter) *RedisLimiter {
	return &RedisLimiter{client: client}
}

// Allow increments key and returns whether the request is within limit for the given window.
func (l *RedisLimiter) Allow(ctx context.Context, key string, limit int, window time.Duration) (Decision, error) {
	if l == nil || l.client == nil {
		return Decision{}, errors.New("redis limiter client is nil")
	}
	if key == "" {
		return Decision{}, errors.New("rate limit key is required")
	}
	if limit <= 0 {
		return Decision{}, errors.New("rate limit must be positive")
	}
	windowMs := window.Milliseconds()
	if windowMs <= 0 {
		return Decision{}, errors.New("rate limit window must be at least 1ms")
	}

	raw, err := fixedWindowScript.Run(ctx, l.client, []string{l.prefix + key}, windowMs).Slice()
	if err != nil {
		return Decision{}, fmt.Errorf("run rate limit script: %w", err)
	}
	if len(raw) != 2 {
		return Decision{}, fmt.Errorf("unexpected rate limit script reply length %d", len(raw))
	}

	count, err := toInt64(raw[0])
	if err != nil {
		return Decision{}, fmt.Errorf("parse rate limit count: %w", err)
	}
	ttlMs, err := toInt64(raw[1])
	if err != nil {
		return Decision{}, fmt.Errorf("parse rate limit ttl: %w", err)
	}

	remaining := max(0, limit-int(count))
	allowed := count <= int64(limit)
	retryAfter := time.Duration(0)
	if !allowed && ttlMs > 0 {
		retryAfter = time.Duration(ttlMs) * time.Millisecond
	}

	return Decision{
		Allowed:    allowed,
		Limit:      limit,
		Remaining:  remaining,
		RetryAfter: retryAfter,
	}, nil
}

func toInt64(v any) (int64, error) {
	switch n := v.(type) {
	case int64:
		return n, nil
	case int:
		return int64(n), nil
	case string:
		return strconv.ParseInt(n, 10, 64)
	default:
		return 0, fmt.Errorf("unsupported integer type %T", v)
	}
}
