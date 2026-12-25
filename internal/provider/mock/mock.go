// Package mock is a fake provider for local dev and tests: it echoes the
// request back without calling any API.
package mock

import (
	"context"
	"io"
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

type stream struct {
	model string
	words []string
	pos   int
	usage api.Usage
}

func (s *stream) Next() (api.ChatChunk, error) {
	if s.pos > len(s.words) {
		return api.ChatChunk{}, io.EOF
	}
	var usage *api.Usage
	choices := []api.ChunkChoice{
		{
			Index:        0,
			Delta:        api.Delta{},
			FinishReason: nil,
		},
	}
	choice := &choices[0]

	if s.pos < len(s.words)-1 {
		role := api.RoleAssistant
		choice.Delta.Role = &role
		choice.Delta.Content = &s.words[s.pos]
	} else if s.pos == len(s.words)-1 {
		finishReason := api.FinishStop
		choice.FinishReason = &finishReason
		choice.Delta.Content = &s.words[s.pos]
	} else {
		choices = choices[1:]
		usage = &s.usage
	}
	s.pos++

	response := api.ChatChunk{
		ID:      "mock-1",
		Created: time.Now().Unix(),
		Object:  "chat.completion.chunk",
		Model:   s.model,
		Choices: choices,
		Usage:   usage,
	}

	return response, nil
}

func (s *stream) Close() error {
	return nil
}

func New(name string) *Provider {
	return &Provider{
		name,
	}
}

func (p *Provider) Chat(_ context.Context, req api.ChatRequest) (api.ChatResponse, error) {
	var input strings.Builder
	for _, m := range req.Messages {
		input.WriteString(m.Content.String())
		input.WriteString("\n")
	}
	reply := "mock reply to: " + input.String()

	// Rough estimate: ~4 characters per token.
	promptTokens := input.Len() / 4
	completionTokens := len(reply) / 4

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
		Usage: api.Usage{
			PromptTokens:     promptTokens,
			CompletionTokens: completionTokens,
			TotalTokens:      promptTokens + completionTokens,
		},
	}, nil
}

func (p *Provider) Type() provider.Type {
	return ProviderType
}

func (p *Provider) Name() string {
	return p.name
}

func (p *Provider) ChatStream(ctx context.Context, req api.ChatRequest) (provider.Stream, error) {
	var input strings.Builder
	for _, m := range req.Messages {
		input.WriteString(m.Content.String())
		input.WriteString("\n")
	}
	reply := "mock reply to: " + input.String()

	// Rough estimate: ~4 characters per token.
	promptTokens := input.Len() / 4
	completionTokens := len(reply) / 4
	usage := api.Usage{
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      promptTokens + completionTokens,
	}

	words := strings.SplitAfter(reply, " ")

	return &stream{
		model: req.Model,
		words: words,
		pos:   0,
		usage: usage,
	}, nil
}
