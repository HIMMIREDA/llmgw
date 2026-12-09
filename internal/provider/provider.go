package provider

import (
	"context"
	"fmt"

	"github.com/HIMMIREDA/llmgw/internal/api"
)

type Provider interface {
	Name() string
	Chat(ctx context.Context, req api.ChatRequest) (api.ChatResponse, error)
}

type Error struct {
	Provider   string
	StatusCode int
	Message    string
}

func (e Error) Error() string {
	return fmt.Sprintf("provider: %s, statusCode: %d, message: %s", e.Provider, e.StatusCode, e.Message)
}
