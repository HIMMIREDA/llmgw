package ratelimit

import (
	"context"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/metric"
)

type InstrumentedRateLimiter struct {
	next    RateLimiter
	metrics *metric.Metrics
}

func NewInstrumentedRateLimiter(
	rateLimiter RateLimiter,
	metrics *metric.Metrics,
) *InstrumentedRateLimiter {
	return &InstrumentedRateLimiter{
		next:    rateLimiter,
		metrics: metrics,
	}
}

func (rl *InstrumentedRateLimiter) Allow(ctx context.Context, client string) (ok bool, retryAfter time.Duration, err error) {
	ok, retryAfter, err = rl.next.Allow(ctx, client)
	if !ok && err == nil {
		rl.metrics.RateLimitedTotal.WithLabelValues(client).Inc()
	}
	return ok, retryAfter, err
}
