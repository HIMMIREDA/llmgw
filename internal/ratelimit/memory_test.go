package ratelimit

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTestLimiter(limits map[string]Limit) (*InMemoryLimiter, *fakeClock) {
	clock := &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	l := NewInMemoryLimiter(limits)
	l.now = clock.now
	return l, clock
}

func allow(t *testing.T, l *InMemoryLimiter, client string) (bool, time.Duration) {
	t.Helper()
	ok, retryAfter, err := l.Allow(context.Background(), client)
	require.NoError(t, err)
	return ok, retryAfter
}

func TestInMemory_BurstThenDeny(t *testing.T) {
	l, _ := newTestLimiter(map[string]Limit{"alice": {PerSecond: 1, Burst: 3}})

	for range 3 {
		ok, retryAfter := allow(t, l, "alice")
		assert.True(t, ok)
		assert.Zero(t, retryAfter)
	}
	ok, retryAfter := allow(t, l, "alice")
	assert.False(t, ok)
	assert.Equal(t, time.Second, retryAfter)
}

func TestInMemory_RefillsAfterRetryAfter(t *testing.T) {
	l, clock := newTestLimiter(map[string]Limit{"alice": {PerSecond: 0.1, Burst: 1}})

	ok, _ := allow(t, l, "alice")
	require.True(t, ok)

	clock.advance(4 * time.Second)
	ok, retryAfter := allow(t, l, "alice")
	require.False(t, ok)
	assert.InDelta(t, 6*time.Second, retryAfter, float64(time.Millisecond))

	clock.advance(retryAfter - time.Millisecond)
	ok, _ = allow(t, l, "alice")
	assert.False(t, ok)

	clock.advance(2 * time.Millisecond)
	ok, _ = allow(t, l, "alice")
	assert.True(t, ok)
}

func TestInMemory_NeverMoreThanBurst(t *testing.T) {
	l, clock := newTestLimiter(map[string]Limit{"alice": {PerSecond: 10, Burst: 2}})

	allow(t, l, "alice")
	clock.advance(24 * time.Hour)

	allowed := 0
	for range 10 {
		if ok, _ := allow(t, l, "alice"); ok {
			allowed++
		}
	}
	assert.Equal(t, 2, allowed)
}

func TestInMemory_ClientsAreIndependent(t *testing.T) {
	l, _ := newTestLimiter(map[string]Limit{
		"alice": {PerSecond: 1, Burst: 1},
		"bob":   {PerSecond: 1, Burst: 1},
	})

	ok, _ := allow(t, l, "alice")
	require.True(t, ok)
	ok, _ = allow(t, l, "alice")
	require.False(t, ok)

	ok, _ = allow(t, l, "bob")
	assert.True(t, ok)
}

func TestInMemory_UnknownClientIsUnlimited(t *testing.T) {
	l, _ := newTestLimiter(map[string]Limit{"alice": {PerSecond: 1, Burst: 1}})

	for range 100 {
		ok, retryAfter := allow(t, l, "mallory")
		require.True(t, ok)
		require.Zero(t, retryAfter)
	}
}

func TestInMemory_Concurrent(t *testing.T) {
	l, _ := newTestLimiter(map[string]Limit{"alice": {PerSecond: 1, Burst: 50}})

	var allowed atomic.Int64
	var wg sync.WaitGroup
	for range 200 {
		wg.Go(func() {
			if ok, _, _ := l.Allow(context.Background(), "alice"); ok {
				allowed.Add(1)
			}
		})
	}
	wg.Wait()

	assert.Equal(t, int64(50), allowed.Load())
}

func TestInMemory_ImplementsRateLimiter(t *testing.T) {
	var _ RateLimiter = NewInMemoryLimiter(nil)
}

func BenchmarkInMemoryLimiter_Allow(b *testing.B) {
	limits := make(map[string]Limit)
	client := "alice"
	limits[client] = Limit{
		PerSecond: 1e12,
		Burst:     1e12,
	}
	rateLimiter := NewInMemoryLimiter(limits)

	for b.Loop() {
		_, _, _ = rateLimiter.Allow(context.Background(), client)
	}
}

func BenchmarkInMemoryLimiterParallel_Allow(b *testing.B) {
	limits := make(map[string]Limit)
	client := "alice"
	limits[client] = Limit{
		PerSecond: 1e12,
		Burst:     1e12,
	}
	rateLimiter := NewInMemoryLimiter(limits)
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _, _ = rateLimiter.Allow(context.Background(), client)
		}
	})
}
