package usage

import (
	"context"
	"time"
)

type Event struct {
	RequestID, Client, Model, Provider string
	PromptTokens, CompletionTokens     int
	CostUSD                            float64
	Cached                             bool
	CreatedAt                          time.Time
}

type ModelUsage struct {
	Model, Provider                string
	Requests, CachedRequests       int
	PromptTokens, CompletionTokens int
	CostUSD                        float64
}

const ProviderCache = "cache"

type Price struct {
	Input  float64
	Output float64
}

type Prices map[string]map[string]Price

func (p Prices) Lookup(provider, model string) (Price, bool) {
	price, ok := p[provider][model]
	return price, ok
}

type Store interface {
	Record(ctx context.Context, e Event) error
	Summary(ctx context.Context, client string, from, to time.Time) ([]ModelUsage, error)
}
