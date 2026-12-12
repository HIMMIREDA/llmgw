package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/config"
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

		got, err := buildModelProviders(conf)
		require.NoError(t, err)

		require.Len(t, got["gpt"], 2)
		assert.Equal(t, "openai", got["gpt"][0].Name())
		assert.Equal(t, "mock", got["gpt"][1].Name())
		require.Len(t, got["mock-model"], 1)
	})

	t.Run("unknown provider type", func(t *testing.T) {
		conf := config.Config{Providers: map[string]config.ProviderConfig{"nope": {}}}
		_, err := buildModelProviders(conf)
		assert.ErrorContains(t, err, "nope")
	})

	t.Run("route to a provider that is not configured", func(t *testing.T) {
		conf := config.Config{
			Providers: map[string]config.ProviderConfig{"mock": {}},
			Routes:    map[string][]string{"m": {"openai"}},
		}
		_, err := buildModelProviders(conf)
		assert.ErrorContains(t, err, `unknown provider "openai"`)
	})
}
