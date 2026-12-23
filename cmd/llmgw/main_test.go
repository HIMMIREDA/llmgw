package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/config"
	"github.com/HIMMIREDA/llmgw/internal/metric"
	"github.com/HIMMIREDA/llmgw/internal/ratelimit"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestBuildModelProviders(t *testing.T) {
	t.Run("routes keep the fallback order", func(t *testing.T) {
		t.Setenv("TEST_OPENAI_KEY", "sk-test")
		conf := config.Config{
			Providers: map[string]config.ProviderConfig{
				"mock":   {},
				"openai": {BaseURL: "http://localhost:1234/v1", APIKeyEnv: "TEST_OPENAI_KEY", Timeout: time.Second},
			},
			Routes: map[string][]string{
				"mock-model": {"mock"},
				"gpt":        {"openai", "mock"},
			},
		}

		got, err := buildModelProviders(conf, metric.New(prometheus.NewRegistry()))
		require.NoError(t, err)

		require.Len(t, got["gpt"], 2)
		assert.Equal(t, "openai", got["gpt"][0].Name())
		assert.Equal(t, "mock", got["gpt"][1].Name())
		require.Len(t, got["mock-model"], 1)
	})

	t.Run("unknown provider type", func(t *testing.T) {
		conf := config.Config{Providers: map[string]config.ProviderConfig{"nope": {}}}
		_, err := buildModelProviders(conf, metric.New(prometheus.NewRegistry()))
		assert.ErrorContains(t, err, "nope")
	})

	t.Run("route to a provider that is not configured", func(t *testing.T) {
		conf := config.Config{
			Providers: map[string]config.ProviderConfig{"mock": {}},
			Routes:    map[string][]string{"m": {"openai"}},
		}
		_, err := buildModelProviders(conf, metric.New(prometheus.NewRegistry()))
		assert.ErrorContains(t, err, `unknown provider "openai"`)
	})
}

func TestSetupMetrics(t *testing.T) {
	reg, m := setupMetrics()
	m.HttpRequestsInFlight.Inc()

	families, err := reg.Gather()
	require.NoError(t, err)

	names := make(map[string]bool)
	for _, f := range families {
		names[f.GetName()] = true
	}
	assert.True(t, names["llmgw_http_requests_in_flight"])
	assert.True(t, names["go_goroutines"])
	assert.True(t, names["process_cpu_seconds_total"])
}

func TestBuildModelProviders_WrapsProvidersWithMetrics(t *testing.T) {
	m := metric.New(prometheus.NewRegistry())
	conf := config.Config{
		Providers: map[string]config.ProviderConfig{"mock": {}},
		Routes:    map[string][]string{"mock-model": {"mock"}},
	}

	got, err := buildModelProviders(conf, m)
	require.NoError(t, err)

	_, err = got["mock-model"][0].Chat(context.Background(), api.ChatRequest{Model: "mock-model"})
	require.NoError(t, err)
	assert.Equal(t, 1.0, testutil.ToFloat64(m.ProviderRequestsTotal.WithLabelValues("mock", "mock-model", "success")))
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestSetupRedisClient(t *testing.T) {
	mr := miniredis.RunT(t)

	t.Run("no cache config", func(t *testing.T) {
		assert.Nil(t, setupRedisClient(config.Config{}, discardLogger()))
	})
	t.Run("bad url", func(t *testing.T) {
		conf := config.Config{Cache: &config.CacheConfig{RedisURL: "http://localhost:6379"}}
		assert.Nil(t, setupRedisClient(conf, discardLogger()))
	})
	t.Run("unreachable", func(t *testing.T) {
		conf := config.Config{Cache: &config.CacheConfig{RedisURL: "redis://127.0.0.1:1"}}
		assert.Nil(t, setupRedisClient(conf, discardLogger()))
	})
	t.Run("reachable", func(t *testing.T) {
		conf := config.Config{Cache: &config.CacheConfig{RedisURL: "redis://" + mr.Addr()}}
		client := setupRedisClient(conf, discardLogger())
		require.NotNil(t, client)
		_ = client.Close()
	})
}

func TestSetupRateLimiter(t *testing.T) {
	limited := config.Config{ClientKeys: []config.ClientKey{
		{Name: "acme", RateLimit: &config.RateLimit{RequestsPerMinute: 60, Burst: 5}},
	}}

	t.Run("no limits configured", func(t *testing.T) {
		assert.Nil(t, setupRateLimiter(config.Config{}, nil, discardLogger()))
	})
	t.Run("without redis uses memory", func(t *testing.T) {
		assert.IsType(t, &ratelimit.InMemoryLimiter{}, setupRateLimiter(limited, nil, discardLogger()))
	})
	t.Run("with redis uses redis", func(t *testing.T) {
		mr := miniredis.RunT(t)
		client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
		t.Cleanup(func() { _ = client.Close() })

		l := setupRateLimiter(limited, client, discardLogger())

		require.IsType(t, &ratelimit.RedisLimiter{}, l)
		ok, _, err := l.Allow(context.Background(), "acme")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, []string{"llmgw:rl:acme"}, mr.Keys())
	})
}
