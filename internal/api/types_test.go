package api

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return b
}

func ptr[T any](v T) *T { return &v }

func TestContentJSON(t *testing.T) {
	tests := []struct {
		name      string
		in        string
		wantText  string
		wantParts int
		wantErr   bool
	}{
		{name: "null", in: `null`},
		{name: "text", in: `"hello"`, wantText: "hello"},
		{name: "text with unicode", in: `"7°C à Paris"`, wantText: "7°C à Paris"},
		{name: "parts", in: `[{"type":"text","text":"what is this?"},{"type":"image_url","image_url":{"url":"https://example.com/a.png","detail":"auto"}}]`, wantParts: 2},
		{name: "number is rejected", in: `42`, wantErr: true},
		{name: "object is rejected", in: `{"a":1}`, wantErr: true},
		{name: "bool is rejected", in: `true`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := []byte(`{"role":"user","content":` + tt.in + `}`)

			var msg Message
			err := json.Unmarshal(in, &msg)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantText, msg.Content.Text)
			assert.Len(t, msg.Content.Parts, tt.wantParts)

			out, err := json.Marshal(msg)
			require.NoError(t, err)
			assert.JSONEq(t, string(in), string(out), "re-encoding must keep the same shape")
		})
	}
}

func TestContentString(t *testing.T) {
	var c Content
	require.NoError(t, json.Unmarshal([]byte(`[{"type":"text","text":"a"},{"type":"image_url","image_url":{"url":"x"}},{"type":"text","text":"b"}]`), &c))
	assert.Contains(t, c.String(), "a")
	assert.Contains(t, c.String(), "b")
	assert.NotContains(t, c.String(), "x", "image parts are not text")
}

func TestRoundTripFixtures(t *testing.T) {
	tests := []struct {
		file string
		into any
	}{
		{"chat_request_full.json", &ChatRequest{}},
		{"chat_request_image.json", &ChatRequest{}},
		{"chat_request_legacy.json", &ChatRequest{}},
		{"chat_response_tool_calls.json", &ChatResponse{}},
		{"chat_response_text.json", &ChatResponse{}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			in := readFixture(t, tt.file)
			require.NoError(t, json.Unmarshal(in, tt.into))
			out, err := json.Marshal(tt.into)
			require.NoError(t, err)
			assert.JSONEq(t, string(in), string(out))
		})
	}
}

func TestFullRequestFields(t *testing.T) {
	var req ChatRequest
	require.NoError(t, json.Unmarshal(readFixture(t, "chat_request_full.json"), &req))

	require.NotNil(t, req.Temperature)
	assert.Equal(t, 0.0, *req.Temperature)

	require.Len(t, req.Messages, 5)
	assistant := req.Messages[2]
	assert.Equal(t, RoleAssistant, assistant.Role)
	assert.Empty(t, assistant.Content.Text, "content was null")
	require.Len(t, assistant.ToolCalls, 2)
	assert.Equal(t, "get_weather", assistant.ToolCalls[0].Function.Name)

	assert.Equal(t, RoleTool, req.Messages[3].Role)
	assert.Equal(t, "call_paris_01", req.Messages[3].ToolCallID)

	require.Len(t, req.Tools, 1)
	assert.JSONEq(t, `"auto"`, string(req.ToolChoice))
}

func TestMissingTemperatureIsNil(t *testing.T) {
	var req ChatRequest
	require.NoError(t, json.Unmarshal([]byte(`{"model":"m","messages":[]}`), &req))
	assert.Nil(t, req.Temperature)
}

func TestLegacyMaxTokens(t *testing.T) {
	var req ChatRequest
	require.NoError(t, json.Unmarshal(readFixture(t, "chat_request_legacy.json"), &req))
	require.NotNil(t, req.TokenLimit())
	assert.Equal(t, 64, *req.TokenLimit())
}

func TestTokenLimit(t *testing.T) {
	tests := []struct {
		name string
		req  ChatRequest
		want *int
	}{
		{"neither set", ChatRequest{}, nil},
		{"only max_completion_tokens", ChatRequest{MaxCompletionTokens: ptr(100)}, ptr(100)},
		{"only deprecated max_tokens", ChatRequest{MaxTokens: ptr(50)}, ptr(50)},
		{"both set, new field wins", ChatRequest{MaxCompletionTokens: ptr(100), MaxTokens: ptr(50)}, ptr(100)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.req.TokenLimit())
		})
	}
}
