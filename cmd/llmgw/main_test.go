package main

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/config"
	"github.com/HIMMIREDA/llmgw/internal/metric"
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
