package cache

import (
	"context"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/metric"
)

type InstrumentedCache struct {
	next    Cache
	metrics *metric.Metrics
}

func NewInstrumentedCache(
	cache Cache,
	metrics *metric.Metrics,
) *InstrumentedCache {
	return &InstrumentedCache{
		next:    cache,
		metrics: metrics,
	}
}

func (cache *InstrumentedCache) Get(ctx context.Context, key string) ([]byte, bool, error) {
	data, found, err := cache.next.Get(ctx, key)
	result := "miss"
	if found {
		result = "hit"
	}
	if err != nil {
		result = "error"
	}
	cache.metrics.CacheRequestsTotal.WithLabelValues(result).Inc()
	return data, found, err
}

func (cache *InstrumentedCache) Set(ctx context.Context, key string, val []byte, ttl time.Duration) error {
	return cache.next.Set(ctx, key, val, ttl)
}
