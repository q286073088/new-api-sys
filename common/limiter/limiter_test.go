package limiter

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAllowRecoversAfterScriptFlush(t *testing.T) {
	for _, tt := range []struct {
		name        string
		consumed    int64
		requested   int64
		wantAllowed bool
		wantTokens  string
	}{
		{name: "new bucket", requested: 60, wantAllowed: true, wantTokens: "0"},
		{name: "preserves partially consumed bucket", consumed: 30, requested: 20, wantAllowed: true, wantTokens: "10"},
		{name: "preserves exhausted bucket", consumed: 60, requested: 1, wantTokens: "0"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx := context.Background()
			server := miniredis.RunT(t)
			server.SetTime(time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC))
			client := redis.NewClient(&redis.Options{Addr: server.Addr()})
			t.Cleanup(func() { _ = client.Close() })
			sha, err := client.ScriptLoad(ctx, rateLimitScript).Result()
			require.NoError(t, err)
			limiter := &RedisLimiter{client: client, limitScriptSHA: sha}
			const key = "rateLimit:script-flush"
			if tt.consumed > 0 {
				allowed, err := limiter.Allow(ctx, key, WithCapacity(60), WithRate(60), WithRequested(tt.consumed))
				require.NoError(t, err)
				require.True(t, allowed)
			}

			require.NoError(t, client.ScriptFlush(ctx).Err())
			allowed, err := limiter.Allow(ctx, key, WithCapacity(60), WithRate(60), WithRequested(tt.requested))
			require.NoError(t, err)
			assert.Equal(t, tt.wantAllowed, allowed)
			tokens, err := client.HGet(ctx, key, "tokens").Result()
			require.NoError(t, err)
			assert.Equal(t, tt.wantTokens, tokens, "script recovery must not reset or double-consume tokens")

			// The restored script must continue enforcing the same bucket.
			allowed, err = limiter.Allow(ctx, key, WithCapacity(60), WithRate(60), WithRequested(tt.requested))
			require.NoError(t, err)
			assert.False(t, allowed)
			tokens, err = client.HGet(ctx, key, "tokens").Result()
			require.NoError(t, err)
			assert.Equal(t, tt.wantTokens, tokens)
		})
	}
}

func TestAllowPropagatesRedisScriptErrors(t *testing.T) {
	for _, flush := range []bool{false, true} {
		name := "cached script failure"
		if flush {
			name = "fallback script failure"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			server := miniredis.RunT(t)
			client := redis.NewClient(&redis.Options{Addr: server.Addr()})
			t.Cleanup(func() { _ = client.Close() })
			sha, err := client.ScriptLoad(ctx, rateLimitScript).Result()
			require.NoError(t, err)
			limiter := &RedisLimiter{client: client, limitScriptSHA: sha}
			const key = "rateLimit:invalid-bucket"
			require.NoError(t, client.Set(ctx, key, "not a hash", 0).Err())
			if flush {
				require.NoError(t, client.ScriptFlush(ctx).Err())
			}

			allowed, err := limiter.Allow(ctx, key)
			require.Error(t, err)
			assert.ErrorContains(t, err, "rate limit failed:")
			assert.ErrorContains(t, err, "WRONGTYPE")
			assert.False(t, allowed)
			value, err := client.Get(ctx, key).Result()
			require.NoError(t, err)
			assert.Equal(t, "not a hash", value)
		})
	}
}
