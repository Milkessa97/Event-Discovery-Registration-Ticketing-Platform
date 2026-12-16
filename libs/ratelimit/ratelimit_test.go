package ratelimit_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"event-platform/libs/ratelimit"
)

type fakeRedisErr string

func (e fakeRedisErr) Error() string { return string(e) }
func (e fakeRedisErr) RedisError()   {}

type fakeScripter struct {
	mu      sync.Mutex
	counts  map[string]int64
	ttlMs   int64
	noscript bool
}

func (f *fakeScripter) Eval(ctx context.Context, _ string, keys []string, _ ...interface{}) *redis.Cmd {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.counts == nil {
		f.counts = make(map[string]int64)
	}
	f.counts[keys[0]]++
	cmd := redis.NewCmd(ctx)
	cmd.SetVal([]interface{}{f.counts[keys[0]], f.ttlMs})
	return cmd
}

func (f *fakeScripter) EvalSha(ctx context.Context, _ string, keys []string, _ ...interface{}) *redis.Cmd {
	cmd := redis.NewCmd(ctx)
	if f.noscript {
		cmd.SetErr(fakeRedisErr("NOSCRIPT No matching script. Please use EVAL."))
		return cmd
	}
	return f.Eval(ctx, "", keys)
}

func (f *fakeScripter) EvalRO(context.Context, string, []string, ...interface{}) *redis.Cmd {
	return nil
}

func (f *fakeScripter) EvalShaRO(context.Context, string, []string, ...interface{}) *redis.Cmd {
	return nil
}

func (f *fakeScripter) ScriptExists(context.Context, ...string) *redis.BoolSliceCmd {
	return nil
}

func (f *fakeScripter) ScriptLoad(context.Context, string) *redis.StringCmd {
	return nil
}

func TestKey(t *testing.T) {
	require.Equal(t, "rl:login_codes:hash123", ratelimit.Key("login_codes", "hash123"))
}

func TestRedisLimiter_AllowEnforcesLimitAndRetryAfter(t *testing.T) {
	ctx := context.Background()
	scripter := &fakeScripter{ttlMs: 45_000, noscript: true}
	limiter := ratelimit.NewRedisLimiter(scripter)
	key := ratelimit.Key("registrations", "user-1")

	d1, err := limiter.Allow(ctx, key, 2, time.Minute)
	require.NoError(t, err)
	require.True(t, d1.Allowed)
	require.Equal(t, 2, d1.Limit)
	require.Equal(t, 1, d1.Remaining)
	require.Zero(t, d1.RetryAfter)

	d2, err := limiter.Allow(ctx, key, 2, time.Minute)
	require.NoError(t, err)
	require.True(t, d2.Allowed)
	require.Equal(t, 0, d2.Remaining)

	d3, err := limiter.Allow(ctx, key, 2, time.Minute)
	require.NoError(t, err)
	require.False(t, d3.Allowed)
	require.Equal(t, 0, d3.Remaining)
	require.Equal(t, 45*time.Second, d3.RetryAfter)
}

func TestRedisLimiter_RejectsInvalidInputs(t *testing.T) {
	ctx := context.Background()
	limiter := ratelimit.NewRedisLimiter(&fakeScripter{ttlMs: 1000})

	_, err := limiter.Allow(ctx, "", 5, time.Minute)
	require.Error(t, err)

	_, err = limiter.Allow(ctx, "rl:x:y", 0, time.Minute)
	require.Error(t, err)

	_, err = limiter.Allow(ctx, "rl:x:y", 5, 0)
	require.Error(t, err)
}
