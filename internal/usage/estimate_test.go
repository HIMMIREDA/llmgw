package usage

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/HIMMIREDA/llmgw/internal/api"
)

func textChunk(text string) api.ChatChunk {
	return api.ChatChunk{Choices: []api.ChunkChoice{{Delta: api.Delta{Content: &text}}}}
}

func TestEstimator(t *testing.T) {
	text := api.Message{Role: api.RoleUser, Content: api.Content{Text: "12345678"}}
	tests := []struct {
		name   string
		req    api.ChatRequest
		chunks []api.ChatChunk
		want   api.Usage
	}{
		{"empty", api.ChatRequest{}, nil, api.Usage{}},
		{"text", api.ChatRequest{Messages: []api.Message{text, text}}, []api.ChatChunk{textChunk("0123456789"), textChunk("0123456789"), {Choices: []api.ChunkChoice{}}}, api.Usage{PromptTokens: 4, CompletionTokens: 5, TotalTokens: 9}},
		{"rounds up", api.ChatRequest{Messages: []api.Message{text}}, []api.ChatChunk{textChunk("1")}, api.Usage{PromptTokens: 2, CompletionTokens: 1, TotalTokens: 3}},
		{"tool calls", api.ChatRequest{Messages: []api.Message{{Role: api.RoleAssistant, ToolCalls: []api.ToolCall{{Function: api.FunctionCall{Name: "name", Arguments: "{\"a\":1} "}}}}}}, nil, api.Usage{PromptTokens: 3, TotalTokens: 3}},
		{"tool calls in the answer", api.ChatRequest{}, []api.ChatChunk{{Choices: []api.ChunkChoice{{Delta: api.Delta{ToolCalls: []api.ChunkToolCall{{Function: api.ChunkFunctionCall{Name: "name", Arguments: "{}  "}}}}}}}}, api.Usage{CompletionTokens: 2, TotalTokens: 2}},
		{"tools", api.ChatRequest{Tools: []api.Tool{{Function: api.FunctionDef{Name: "name", Description: "desc", Parameters: json.RawMessage("{}  ")}}}}, nil, api.Usage{PromptTokens: 3, TotalTokens: 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var e Estimator
			for _, chunk := range tt.chunks {
				e.Add(chunk)
			}
			assert.Equal(t, tt.want, e.Usage(tt.req))
		})
	}
}
