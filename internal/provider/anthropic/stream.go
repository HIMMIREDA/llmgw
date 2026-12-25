package anthropic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/provider/sse"
)

type streamEvent struct {
	Type         string           `json:"type"`
	Message      messagesResponse `json:"message"`       // message_start
	ContentBlock contentBlock     `json:"content_block"` // content_block_start
	Delta        struct {
		Type        string `json:"type"`
		Text        string `json:"text"`         // text_delta
		PartialJSON string `json:"partial_json"` // input_json_delta
		StopReason  string `json:"stop_reason"`  // message_delta
	} `json:"delta"`
	Usage struct { // message_delta, cumulative
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

type stream struct {
	body   io.Closer
	events *sse.Reader

	id      string
	model   string
	created int64
	usage   api.Usage

	started   bool // a chunk was returned
	finished  bool // message_stop was received
	toolIndex int  // OpenAI counts tool calls, Anthropic counts all blocks
	inTool    bool
	hasArgs   bool // the current tool call received arguments
}

func (p *Provider) ChatStream(ctx context.Context, req api.ChatRequest) (provider.Stream, error) {
	body, err := toAnthropicRequest(req)
	if err != nil {
		return nil, &provider.Error{Provider: p.Name(), StatusCode: http.StatusBadRequest, Message: err.Error()}
	}
	body.Stream = true
	httpReq, err := p.newRequest(ctx, body)
	if err != nil {
		return nil, err
	}

	resp, err := sse.Do(httpReq, p.timeout)
	if err != nil {
		return nil, fmt.Errorf("anthropic: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close() //nolint:errcheck
		return nil, decodeError(p.Name(), resp)
	}
	return &stream{
		body:      resp.Body,
		events:    sse.NewReader(resp.Body),
		created:   time.Now().Unix(),
		toolIndex: -1,
	}, nil
}

func (s *stream) Close() error {
	return s.body.Close()
}

// Next reads events until one of them gives something to send. Events we don't
// know are skipped: Anthropic can add new ones at any time.
func (s *stream) Next() (api.ChatChunk, error) {
	if s.finished {
		return api.ChatChunk{}, io.EOF
	}
	for {
		data, err := s.events.Next()
		if err != nil {
			return api.ChatChunk{}, fmt.Errorf("anthropic: read stream: %w", err)
		}
		var e streamEvent
		if err := json.Unmarshal(data, &e); err != nil {
			return api.ChatChunk{}, fmt.Errorf("anthropic: decode event: %w", err)
		}

		switch e.Type {
		case "message_start":
			// Not sent on its own: the role goes out with the first content, so
			// the gateway can still fall back if the stream breaks before it.
			s.id = e.Message.ID
			s.model = e.Message.Model
			s.setUsage(e.Message.Usage.InputTokens, e.Message.Usage.OutputTokens)

		case "content_block_start":
			s.inTool = e.ContentBlock.Type == "tool_use"
			if s.inTool {
				s.toolIndex++
				s.hasArgs = false
				return s.toolChunk(api.ChunkToolCall{
					ID:       e.ContentBlock.ID,
					Type:     api.ToolTypeFunction,
					Function: api.ChunkFunctionCall{Name: e.ContentBlock.Name},
				}), nil
			}

		case "content_block_delta":
			switch {
			case e.Delta.Type == "text_delta" && e.Delta.Text != "":
				return s.chunk(api.Delta{Content: &e.Delta.Text}, nil), nil
			case e.Delta.Type == "input_json_delta" && e.Delta.PartialJSON != "" && s.inTool:
				s.hasArgs = true
				return s.toolChunk(api.ChunkToolCall{Function: api.ChunkFunctionCall{Arguments: e.Delta.PartialJSON}}), nil
			}

		case "content_block_stop":
			// A tool without arguments sends none, but OpenAI clients parse them as JSON.
			if s.inTool && !s.hasArgs {
				s.inTool = false
				return s.toolChunk(api.ChunkToolCall{Function: api.ChunkFunctionCall{Arguments: "{}"}}), nil
			}
			s.inTool = false

		case "message_delta":
			s.setUsage(e.Usage.InputTokens, e.Usage.OutputTokens)
			if e.Delta.StopReason != "" {
				return s.chunk(api.Delta{}, new(toFinishReason(e.Delta.StopReason))), nil
			}

		case "message_stop":
			s.finished = true
			// Some compatible servers don't report usage: 0 would hide that from the gateway.
			if s.usage.TotalTokens == 0 {
				return api.ChatChunk{}, io.EOF
			}
			chunk := s.chunk(api.Delta{}, nil)
			chunk.Choices = []api.ChunkChoice{}
			chunk.Usage = &s.usage
			return chunk, nil

		case "error":
			return api.ChatChunk{}, fmt.Errorf("anthropic: %s: %s", e.Error.Type, e.Error.Message)
		}
	}
}

// setUsage keeps the last value received. Zero means that the event didn't have it.
func (s *stream) setUsage(input, output int) {
	if input > 0 {
		s.usage.PromptTokens = input
	}
	if output > 0 {
		s.usage.CompletionTokens = output
	}
	s.usage.TotalTokens = s.usage.PromptTokens + s.usage.CompletionTokens
}

func (s *stream) toolChunk(call api.ChunkToolCall) api.ChatChunk {
	call.Index = s.toolIndex
	return s.chunk(api.Delta{ToolCalls: []api.ChunkToolCall{call}}, nil)
}

func (s *stream) chunk(delta api.Delta, finish *api.FinishReason) api.ChatChunk {
	if !s.started {
		s.started = true
		delta.Role = new(api.RoleAssistant)
	}
	return api.ChatChunk{
		ID:      s.id,
		Object:  api.ObjectChatChunk,
		Created: s.created,
		Model:   s.model,
		Choices: []api.ChunkChoice{{Delta: delta, FinishReason: finish}},
	}
}
