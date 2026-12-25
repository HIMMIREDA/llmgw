// Package mock is a fake provider for local dev and tests: it echoes the
// request back without calling any API.
package mock

import (
	"context"
	"strings"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

const ProviderType provider.Type = "mock"

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	name string
}

func New(name string) *Provider {
	return &Provider{
		name,
	}
}

func (p *Provider) Chat(_ context.Context, req api.ChatRequest) (api.ChatResponse, error) {
	reply, usage := answer(req)

	return api.ChatResponse{
		ID:      "mock-1",
		Created: time.Now().Unix(),
		Object:  "chat.completion",
		Model:   req.Model,
		Choices: []api.Choice{{
			Index:        0,
			Message:      api.Message{Role: api.RoleAssistant, Content: api.Content{Text: reply}},
			FinishReason: api.FinishStop,
		}},
		Usage: usage,
	}, nil
}

func (p *Provider) ChatStream(_ context.Context, req api.ChatRequest) (provider.Stream, error) {
	reply, usage := answer(req)
	return &stream{
		model: req.Model,
		words: strings.SplitAfter(reply, " "),
		usage: usage,
	}, nil
}

func answer(req api.ChatRequest) (string, api.Usage) {
	var input strings.Builder
	for _, m := range req.Messages {
		input.WriteString(m.Content.String())
		input.WriteString("\n")
	}
	reply := "mock reply to: " + input.String()

	// Rough estimate: ~4 characters per token.
	promptTokens := input.Len() / 4
	completionTokens := len(reply) / 4
	return reply, api.Usage{
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      promptTokens + completionTokens,
	}
}

func (p *Provider) Type() provider.Type {
	return ProviderType
}

func (p *Provider) Name() string {
	return p.name
}
