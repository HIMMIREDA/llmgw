package ratelimit

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"

	"github.com/HIMMIREDA/llmgw/internal/metric"
)

type stubLimiter struct {
	ok         bool
	retryAfter time.Duration
	err        error
}

func (s stubLimiter) Allow(context.Context, string) (bool, time.Duration, error) {
	return s.ok, s.retryAfter, s.err
}

func TestInstrumentedRateLimiter(t *testing.T) {
	tests := []struct {
		name    string
		stub    stubLimiter
		limited float64
	}{
		{"allowed", stubLimiter{ok: true}, 0},
		{"limited", stubLimiter{ok: false, retryAfter: 3 * time.Second}, 1},
		{"limiter error is not a 429", stubLimiter{ok: false, err: errors.New("redis down")}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := metric.New(prometheus.NewRegistry())
			l := NewInstrumentedRateLimiter(tt.stub, m)

			ok, retryAfter, err := l.Allow(context.Background(), "acme")

			assert.Equal(t, tt.stub.ok, ok)
			assert.Equal(t, tt.stub.retryAfter, retryAfter)
			assert.Equal(t, tt.stub.err, err)
			assert.Equal(t, tt.limited, testutil.ToFloat64(m.RateLimitedTotal.WithLabelValues("acme")))
		})
	}
}
