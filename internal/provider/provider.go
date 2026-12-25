package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/HIMMIREDA/llmgw/internal/api"
)

type Provider interface {
	Name() string
	Type() Type
	Chat(ctx context.Context, req api.ChatRequest) (api.ChatResponse, error)
	ChatStream(ctx context.Context, req api.ChatRequest) (Stream, error)
}

// Stream gives the answer piece by piece.
type Stream interface {
	// Next returns io.EOF when the answer is complete. Any other error means that
	// it was cut. If the provider reports usage, one of the last chunks has it.
	Next() (api.ChatChunk, error)
	Close() error
}

type Error struct {
	Provider   string
	StatusCode int
	Message    string
}

type Type string

func (e Error) Error() string {
	return fmt.Sprintf("provider: %s, statusCode: %d, message: %s", e.Provider, e.StatusCode, e.Message)
}

func IsRetryable(err error) bool {
	providerError := &Error{}
	if errors.Is(err, context.Canceled) {
		return false
	}

	if !errors.As(err, &providerError) {
		return true
	}

	retryableStatusCodes := []int{
		http.StatusRequestTimeout,
		http.StatusTooManyRequests,
		http.StatusUnauthorized,
		http.StatusPaymentRequired,
		http.StatusForbidden,
	}
	if slices.Contains(retryableStatusCodes, providerError.StatusCode) || providerError.StatusCode >= http.StatusInternalServerError {
		return true
	}

	return false
}
