package usage

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/HIMMIREDA/llmgw/internal/api"
)

func TestCost(t *testing.T) {
	tests := []struct {
		name  string
		price Price
		usage api.Usage
		want  float64
	}{
		{"prompt and completion", Price{Input: 0.59, Output: 0.79}, api.Usage{PromptTokens: 2000, CompletionTokens: 500}, 0.001575},
		{"one million tokens each", Price{Input: 3, Output: 15}, api.Usage{PromptTokens: 1_000_000, CompletionTokens: 1_000_000}, 18},
		{"free model", Price{}, api.Usage{PromptTokens: 5000, CompletionTokens: 5000}, 0},
		{"zero tokens", Price{Input: 3, Output: 15}, api.Usage{}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.InDelta(t, tt.want, Cost(tt.price, tt.usage), 1e-12)
		})
	}
}

func TestPricesLookup(t *testing.T) {
	prices := Prices{
		"groq":       {"llama": {Input: 0.59, Output: 0.79}},
		"openrouter": {"llama": {Input: 0.12, Output: 0.30}},
	}

	groq, ok := prices.Lookup("groq", "llama")
	assert.True(t, ok)
	openrouter, ok := prices.Lookup("openrouter", "llama")
	assert.True(t, ok)
	assert.NotEqual(t, groq, openrouter)

	_, ok = prices.Lookup("groq", "unknown")
	assert.False(t, ok)
	_, ok = prices.Lookup("unknown", "llama")
	assert.False(t, ok)
	_, ok = Prices(nil).Lookup("groq", "llama")
	assert.False(t, ok)
}
