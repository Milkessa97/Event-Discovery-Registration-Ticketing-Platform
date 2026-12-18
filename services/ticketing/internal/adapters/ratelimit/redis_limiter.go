// Package ratelimit adapts libs/ratelimit to ticketing's app.RateLimiter port.
package ratelimit

import (
	"context"
	"time"

	"event-platform/libs/ratelimit"
)

// RedisAdapter bridges libs/ratelimit.Limiter onto app.RateLimiter.
type RedisAdapter struct {
	limiter ratelimit.Limiter
}

// NewRedisAdapter constructs a RedisAdapter.
func NewRedisAdapter(limiter ratelimit.Limiter) *RedisAdapter {
	return &RedisAdapter{limiter: limiter}
}

// Allow checks per-route, per-subject throttles using rl:{route}:{subject}.
func (a *RedisAdapter) Allow(ctx context.Context, route, subject string, limit int, window time.Duration) (bool, time.Duration, error) {
	if a == nil || a.limiter == nil {
		return true, 0, nil
	}
	dec, err := a.limiter.Allow(ctx, ratelimit.Key(route, subject), limit, window)
	if err != nil {
		return false, 0, err
	}
	return dec.Allowed, dec.RetryAfter, nil
}
