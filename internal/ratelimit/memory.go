package ratelimit

import (
	"context"
	"math"
	"sync"
	"time"
)

type Limit struct {
	PerSecond float64
	Burst     float64
}

type bucket struct {
	tokens float64
	last   time.Time
}

type InMemoryLimiter struct {
	mu      sync.Mutex
	limits  map[string]Limit
	buckets map[string]*bucket
	now     func() time.Time
}

func NewInMemoryLimiter(limits map[string]Limit) *InMemoryLimiter {

	return &InMemoryLimiter{
		mu:      sync.Mutex{},
		limits:  limits,
		buckets: make(map[string]*bucket),
		now:     time.Now,
	}
}

func (limiter *InMemoryLimiter) Allow(ctx context.Context, client string) (bool, time.Duration, error) {
	limiter.mu.Lock()
	defer limiter.mu.Unlock()
	now := limiter.now()
	clientLimit, ok := limiter.limits[client]
	if !ok {
		return true, 0, nil
	}

	if _, ok := limiter.buckets[client]; !ok {
		limiter.buckets[client] = &bucket{
			tokens: clientLimit.Burst,
			last:   now,
		}
	}

	clientBucket := limiter.buckets[client]
	clientBucket.tokens = math.Min(clientBucket.tokens+now.Sub(clientBucket.last).Seconds()*clientLimit.PerSecond, clientLimit.Burst)
	clientBucket.last = now
	if clientBucket.tokens >= 1 {
		clientBucket.tokens -= 1
		return true, 0, nil
	}

	numOfSecs := (1 - clientBucket.tokens) / clientLimit.PerSecond
	return false, time.Duration(numOfSecs * float64(time.Second)), nil

}
