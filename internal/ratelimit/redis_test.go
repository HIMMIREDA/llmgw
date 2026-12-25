package ratelimit

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newRedisTestLimiter(t *testing.T, mr *miniredis.Miniredis, limits map[string]Limit, clock *fakeClock) *RedisLimiter {
	t.Helper()
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = client.Close() })
	l := NewRedisLimiter(client, limits, slog.New(slog.NewTextHandler(io.Discard, nil)))
	l.now = clock.now
	l.timeout = 30 * time.Second
	return l
}

func newClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func allowRedis(t *testing.T, l *RedisLimiter, client string) (bool, time.Duration) {
	t.Helper()
	ok, retryAfter, err := l.Allow(context.Background(), client)
	require.NoError(t, err)
	return ok, retryAfter
}

func TestRedis_BurstThenDeny(t *testing.T) {
	mr := miniredis.RunT(t)
	l := newRedisTestLimiter(t, mr, map[string]Limit{"alice": {PerSecond: 1, Burst: 3}}, newClock())

	for range 3 {
		ok, retryAfter := allowRedis(t, l, "alice")
		assert.True(t, ok)
		assert.Zero(t, retryAfter)
	}
	ok, retryAfter := allowRedis(t, l, "alice")
	assert.False(t, ok)
	assert.InDelta(t, time.Second, retryAfter, float64(time.Millisecond))
}

func TestRedis_RefillsAfterRetryAfter(t *testing.T) {
	mr := miniredis.RunT(t)
	clock := newClock()
	l := newRedisTestLimiter(t, mr, map[string]Limit{"alice": {PerSecond: 0.1, Burst: 1}}, clock)

	ok, _ := allowRedis(t, l, "alice")
	require.True(t, ok)

	clock.advance(4 * time.Second)
	ok, retryAfter := allowRedis(t, l, "alice")
	require.False(t, ok)
	assert.InDelta(t, 6*time.Second, retryAfter, float64(time.Millisecond))

	clock.advance(retryAfter - 10*time.Millisecond)
	ok, _ = allowRedis(t, l, "alice")
	assert.False(t, ok)

	clock.advance(20 * time.Millisecond)
	ok, _ = allowRedis(t, l, "alice")
	assert.True(t, ok)
}

func TestRedis_KeepsRefillingAcrossManyCalls(t *testing.T) {
	mr := miniredis.RunT(t)
	clock := newClock()
	l := newRedisTestLimiter(t, mr, map[string]Limit{"alice": {PerSecond: 1, Burst: 1}}, clock)

	for range 5 {
		ok, _ := allowRedis(t, l, "alice")
		require.True(t, ok)
		ok, _ = allowRedis(t, l, "alice")
		require.False(t, ok)
		clock.advance(time.Second)
	}
}

func TestRedis_NeverMoreThanBurst(t *testing.T) {
	mr := miniredis.RunT(t)
	clock := newClock()
	l := newRedisTestLimiter(t, mr, map[string]Limit{"alice": {PerSecond: 1, Burst: 2}}, clock)

	clock.advance(time.Hour)
	allowed := 0
	for range 5 {
		if ok, _ := allowRedis(t, l, "alice"); ok {
			allowed++
		}
	}
	assert.Equal(t, 2, allowed)
}

func TestRedis_ClientsAreIndependent(t *testing.T) {
	mr := miniredis.RunT(t)
	l := newRedisTestLimiter(t, mr, map[string]Limit{
		"alice": {PerSecond: 1, Burst: 1},
		"bob":   {PerSecond: 1, Burst: 1},
	}, newClock())

	ok, _ := allowRedis(t, l, "alice")
	require.True(t, ok)
	ok, _ = allowRedis(t, l, "alice")
	require.False(t, ok)

	ok, _ = allowRedis(t, l, "bob")
	assert.True(t, ok)
}

func TestRedis_UnknownClientIsUnlimitedAndTouchesNothing(t *testing.T) {
	mr := miniredis.RunT(t)
	l := newRedisTestLimiter(t, mr, map[string]Limit{"alice": {PerSecond: 1, Burst: 1}}, newClock())

	for range 10 {
		ok, retryAfter := allowRedis(t, l, "mallory")
		assert.True(t, ok)
		assert.Zero(t, retryAfter)
	}
	assert.Empty(t, mr.Keys())
}

func TestRedis_ConcurrentCallsSpendExactlyBurst(t *testing.T) {
	mr := miniredis.RunT(t)
	l := newRedisTestLimiter(t, mr, map[string]Limit{"alice": {PerSecond: 0.001, Burst: 50}}, newClock())

	var allowed, failed atomic.Int64
	var wg sync.WaitGroup
	for range 200 {
		wg.Go(func() {
			ok, _, err := l.Allow(context.Background(), "alice")
			if err != nil {
				failed.Add(1)
			} else if ok {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()

	assert.Zero(t, failed.Load())
	assert.Equal(t, int64(50), allowed.Load())
}

func TestRedis_ReplicasShareOneBucket(t *testing.T) {
	mr := miniredis.RunT(t)
	clock := newClock()
	limits := map[string]Limit{"alice": {PerSecond: 1, Burst: 2}}
	a := newRedisTestLimiter(t, mr, limits, clock)
	b := newRedisTestLimiter(t, mr, limits, clock)

	ok, _ := allowRedis(t, a, "alice")
	require.True(t, ok)
	ok, _ = allowRedis(t, b, "alice")
	require.True(t, ok)

	ok, _ = allowRedis(t, a, "alice")
	assert.False(t, ok)
	ok, _ = allowRedis(t, b, "alice")
	assert.False(t, ok)
}

func TestRedis_ClockBehindDoesNotCreateTokens(t *testing.T) {
	mr := miniredis.RunT(t)
	limits := map[string]Limit{"alice": {PerSecond: 1, Burst: 1}}
	clockA := newClock()
	clockB := &fakeClock{t: clockA.t.Add(-2 * time.Second)}
	a := newRedisTestLimiter(t, mr, limits, clockA)
	b := newRedisTestLimiter(t, mr, limits, clockB)

	ok, _ := allowRedis(t, a, "alice")
	require.True(t, ok)

	clockB.advance(100 * time.Millisecond)
	ok, _ = allowRedis(t, b, "alice")
	require.False(t, ok)

	clockA.advance(200 * time.Millisecond)
	ok, _ = allowRedis(t, a, "alice")
	assert.False(t, ok)
}

func TestRedis_KeyLayoutAndTTL(t *testing.T) {
	mr := miniredis.RunT(t)
	l := newRedisTestLimiter(t, mr, map[string]Limit{"alice": {PerSecond: 0.1, Burst: 10}}, newClock())

	allowRedis(t, l, "alice")

	require.Equal(t, []string{"llmgw:rl:alice"}, mr.Keys())
	ttl := mr.TTL("llmgw:rl:alice")
	assert.GreaterOrEqual(t, ttl, 100*time.Second)
	assert.LessOrEqual(t, ttl, 2*time.Minute)
}

func TestRedis_ExpiredBucketComesBackFull(t *testing.T) {
	mr := miniredis.RunT(t)
	clock := newClock()
	l := newRedisTestLimiter(t, mr, map[string]Limit{"alice": {PerSecond: 1, Burst: 3}}, clock)

	for range 3 {
		allowRedis(t, l, "alice")
	}
	ttl := mr.TTL("llmgw:rl:alice")
	clock.advance(ttl)
	mr.FastForward(ttl)
	require.Empty(t, mr.Keys())

	allowed := 0
	for range 5 {
		if ok, _ := allowRedis(t, l, "alice"); ok {
			allowed++
		}
	}
	assert.Equal(t, 3, allowed)
}

func TestRedis_DownFailsOpenWithError(t *testing.T) {
	mr := miniredis.RunT(t)
	l := newRedisTestLimiter(t, mr, map[string]Limit{"alice": {PerSecond: 1, Burst: 1}}, newClock())
	mr.Close()

	var ok bool
	var err error
	assert.NotPanics(t, func() { ok, _, err = l.Allow(context.Background(), "alice") })
	assert.True(t, ok)
	assert.Error(t, err)
}

func TestRedis_ImplementsRateLimiter(t *testing.T) {
	var _ RateLimiter = NewRedisLimiter(nil, nil, nil)
}
