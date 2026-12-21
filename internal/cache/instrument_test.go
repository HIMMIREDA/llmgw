package cache

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/metric"
)

type stubCache struct {
	data   []byte
	found  bool
	err    error
	setKey string
}

func (s *stubCache) Get(context.Context, string) ([]byte, bool, error) {
	return s.data, s.found, s.err
}

func (s *stubCache) Set(_ context.Context, key string, _ []byte, _ time.Duration) error {
	s.setKey = key
	return s.err
}

func TestInstrumentedCache_Get(t *testing.T) {
	tests := []struct {
		name   string
		stub   stubCache
		result string
	}{
		{"hit", stubCache{data: []byte("x"), found: true}, "hit"},
		{"miss", stubCache{}, "miss"},
		{"error", stubCache{err: errors.New("redis down")}, "error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := metric.New(prometheus.NewRegistry())
			c := NewInstrumentedCache(&tt.stub, m)

			data, found, err := c.Get(context.Background(), "k")

			assert.Equal(t, tt.stub.data, data)
			assert.Equal(t, tt.stub.found, found)
			assert.Equal(t, tt.stub.err, err)
			assert.Equal(t, 1.0, testutil.ToFloat64(m.CacheRequestsTotal.WithLabelValues(tt.result)))
			assert.Equal(t, 1, testutil.CollectAndCount(m.CacheRequestsTotal))
		})
	}
}

func TestInstrumentedCache_SetPassesThroughWithoutCounting(t *testing.T) {
	m := metric.New(prometheus.NewRegistry())
	stub := &stubCache{}
	c := NewInstrumentedCache(stub, m)

	require.NoError(t, c.Set(context.Background(), "k", []byte("v"), time.Minute))

	assert.Equal(t, "k", stub.setKey)
	assert.Equal(t, 0, testutil.CollectAndCount(m.CacheRequestsTotal))
}
