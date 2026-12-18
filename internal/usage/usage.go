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
	Model                          string
	Requests, CachedRequests       int
	PromptTokens, CompletionTokens int
	CostUSD                        float64
}

type Store interface {
	Record(ctx context.Context, e Event) error
	Summary(ctx context.Context, client string, from, to time.Time) ([]ModelUsage, error)
}
