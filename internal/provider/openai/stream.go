package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/provider/sse"
)

type stream struct {
	body   io.Closer
	events *sse.Reader
}

func (p *Provider) ChatStream(ctx context.Context, req api.ChatRequest) (provider.Stream, error) {
	req.Stream = true
	req.StreamOptions = &api.StreamOptions{IncludeUsage: true}
	httpReq, err := p.newRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	resp, err := sse.Do(httpReq, p.timeout)
	if err != nil {
		return nil, fmt.Errorf("openai: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close() //nolint:errcheck
		return nil, p.decodeError(resp)
	}
	return &stream{body: resp.Body, events: sse.NewReader(resp.Body)}, nil
}

func (s *stream) Next() (api.ChatChunk, error) {
	data, err := s.events.Next()
	if err != nil {
		return api.ChatChunk{}, fmt.Errorf("openai: read stream: %w", err)
	}
	if string(data) == "[DONE]" {
		return api.ChatChunk{}, io.EOF
	}

	var event struct {
		api.ChatChunk
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(data, &event); err != nil {
		return api.ChatChunk{}, fmt.Errorf("openai: decode chunk: %w", err)
	}
	if event.Error != nil {
		return api.ChatChunk{}, fmt.Errorf("openai: upstream error: %s", event.Error.Message)
	}
	return event.ChatChunk, nil
}

func (s *stream) Close() error {
	return s.body.Close()
}
