package ratelimit

import (
	"context"
	"time"
)

type RateLimiter interface {
	Allow(ctx context.Context, client string) (ok bool, retryAfter time.Duration, err error)
}
