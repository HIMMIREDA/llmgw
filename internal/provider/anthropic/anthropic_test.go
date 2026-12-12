package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

func ptr[T any](v T) *T { return &v }

// fakeAnthropic starts a server that records the request it gets and answers
// with the given status and body.
func fakeAnthropic(t *testing.T, status int, body string) (*httptest.Server, *http.Request, *[]byte) {
	t.Helper()
	var gotReq http.Request
	var gotBody []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotReq = *r
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &gotReq, &gotBody
}

func TestChat_TextRoundTrip(t *testing.T) {
	srv, gotReq, gotBody := fakeAnthropic(t, http.StatusOK, `{
		"id":"msg_1","type":"message","role":"assistant","model":"claude-sonnet-5-5",
		"content":[{"type":"text","text":"Hello "},{"type":"text","text":"there"}],
		"stop_reason":"end_turn",
		"usage":{"input_tokens":12,"output_tokens":3}}`)

	p := New("anthropic", srv.URL, "test-key", 5*time.Second)
	resp, err := p.Chat(context.Background(), api.ChatRequest{
		Model: "claude-sonnet-5-5",
		Messages: []api.Message{
			{Role: api.RoleSystem, Content: api.Content{Text: "Be brief."}},
			{Role: api.RoleUser, Content: api.Content{Text: "Hi"}},
		},
		MaxCompletionTokens: ptr(100),
	})
	require.NoError(t, err)

	// What we sent.
	assert.Equal(t, http.MethodPost, gotReq.Method)
	assert.Equal(t, "/messages", gotReq.URL.Path)
	assert.Equal(t, "test-key", gotReq.Header.Get("x-api-key"))
	assert.Equal(t, APIVersion, gotReq.Header.Get("anthropic-version"))
	assert.JSONEq(t, `{
		"model":"claude-sonnet-5-5","max_tokens":100,"system":"Be brief.",
		"messages":[{"role":"user","content":[{"type":"text","text":"Hi"}]}]}`, string(*gotBody))

	// What we returned.
	assert.Equal(t, "msg_1", resp.ID)
	assert.Equal(t, "chat.completion", resp.Object)
	require.Len(t, resp.Choices, 1)
	assert.Equal(t, api.RoleAssistant, resp.Choices[0].Message.Role)
	assert.Equal(t, "Hello there", resp.Choices[0].Message.Content.Text)
	assert.Equal(t, api.FinishStop, resp.Choices[0].FinishReason)
	assert.Equal(t, api.Usage{PromptTokens: 12, CompletionTokens: 3, TotalTokens: 15}, resp.Usage)
}

func TestChat_ToolUseResponse(t *testing.T) {
	srv, _, _ := fakeAnthropic(t, http.StatusOK, `{
		"id":"msg_2","model":"claude-sonnet-5-5",
		"content":[
			{"type":"text","text":"Checking."},
			{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{"city":"Paris"}}],
		"stop_reason":"tool_use",
		"usage":{"input_tokens":1,"output_tokens":1}}`)

	resp, err := New("anthropic", srv.URL, "k", time.Second).Chat(context.Background(), api.ChatRequest{
		Model:    "claude-sonnet-5-5",
		Messages: []api.Message{{Role: api.RoleUser, Content: api.Content{Text: "Weather?"}}},
	})
	require.NoError(t, err)

	msg := resp.Choices[0].Message
	assert.Equal(t, api.FinishToolCalls, resp.Choices[0].FinishReason)
	assert.Equal(t, "Checking.", msg.Content.Text)
	require.Len(t, msg.ToolCalls, 1)
	assert.Equal(t, "toolu_1", msg.ToolCalls[0].ID)
	assert.Equal(t, api.ToolTypeFunction, msg.ToolCalls[0].Type)
	assert.Equal(t, "get_weather", msg.ToolCalls[0].Function.Name)
	assert.JSONEq(t, `{"city":"Paris"}`, msg.ToolCalls[0].Function.Arguments)
}

func TestToAnthropicRequest(t *testing.T) {
	tests := []struct {
		name string
		req  api.ChatRequest
		want string // expected JSON body
	}{
		{
			name: "default max_tokens, developer joins system",
			req: api.ChatRequest{Model: "m", Messages: []api.Message{
				{Role: api.RoleSystem, Content: api.Content{Text: "A"}},
				{Role: api.RoleDeveloper, Content: api.Content{Text: "B"}},
				{Role: api.RoleUser, Content: api.Content{Text: "hi"}},
			}},
			want: `{"model":"m","max_tokens":4096,"system":"A\n\nB",
				"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}]}`,
		},
		{
			name: "deprecated max_tokens is used; temperature is dropped (400 on API 2026-10-21)",
			req: api.ChatRequest{Model: "m", MaxTokens: ptr(50), Temperature: ptr(0.2), Messages: []api.Message{
				{Role: api.RoleUser, Content: api.Content{Text: "hi"}},
			}},
			want: `{"model":"m","max_tokens":50,
				"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}]}`,
		},
		{
			name: "images: data URL and https URL",
			req: api.ChatRequest{Model: "m", Messages: []api.Message{
				{Role: api.RoleUser, Content: api.Content{Parts: []api.ContentPart{
					{Type: api.ContentPartText, Text: "what is this?"},
					{Type: api.ContentPartImageURL, ImageURL: &api.ImageURL{URL: "data:image/png;base64,iVBORw0KGgo="}},
					{Type: api.ContentPartImageURL, ImageURL: &api.ImageURL{URL: "https://example.com/cat.jpg"}},
				}}},
			}},
			want: `{"model":"m","max_tokens":4096,"messages":[{"role":"user","content":[
				{"type":"text","text":"what is this?"},
				{"type":"image","source":{"type":"base64","media_type":"image/png","data":"iVBORw0KGgo="}},
				{"type":"image","source":{"type":"url","url":"https://example.com/cat.jpg"}}]}]}`,
		},
		{
			name: "tool round trip: tool_calls become tool_use, tool results merge into one user turn",
			req: api.ChatRequest{
				Model: "m",
				Tools: []api.Tool{{Type: api.ToolTypeFunction, Function: api.FunctionDef{
					Name: "get_weather", Description: "Get weather",
					Parameters: json.RawMessage(`{"type":"object","properties":{"city":{"type":"string"}}}`),
				}}},
				ToolChoice:        json.RawMessage(`"required"`),
				ParallelToolCalls: ptr(false),
				Messages: []api.Message{
					{Role: api.RoleUser, Content: api.Content{Text: "Paris and Rome?"}},
					{Role: api.RoleAssistant, ToolCalls: []api.ToolCall{
						{ID: "c1", Type: api.ToolTypeFunction, Function: api.FunctionCall{Name: "get_weather", Arguments: `{"city":"Paris"}`}},
						{ID: "c2", Type: api.ToolTypeFunction, Function: api.FunctionCall{Name: "get_weather", Arguments: `{"city":"Rome"}`}},
					}},
					{Role: api.RoleTool, ToolCallID: "c1", Content: api.Content{Text: "sunny"}},
					{Role: api.RoleTool, ToolCallID: "c2", Content: api.Content{Text: "rainy"}},
				},
			},
			want: `{"model":"m","max_tokens":4096,
				"messages":[
					{"role":"user","content":[{"type":"text","text":"Paris and Rome?"}]},
					{"role":"assistant","content":[
						{"type":"tool_use","id":"c1","name":"get_weather","input":{"city":"Paris"}},
						{"type":"tool_use","id":"c2","name":"get_weather","input":{"city":"Rome"}}]},
					{"role":"user","content":[
						{"type":"tool_result","tool_use_id":"c1","content":"sunny"},
						{"type":"tool_result","tool_use_id":"c2","content":"rainy"}]}],
				"tools":[{"name":"get_weather","description":"Get weather",
					"input_schema":{"type":"object","properties":{"city":{"type":"string"}}}}],
				"tool_choice":{"type":"any","disable_parallel_tool_use":true}}`,
		},
		{
			name: "named tool_choice",
			req: api.ChatRequest{
				Model:      "m",
				ToolChoice: json.RawMessage(`{"type":"function","function":{"name":"get_weather"}}`),
				Messages:   []api.Message{{Role: api.RoleUser, Content: api.Content{Text: "hi"}}},
			},
			want: `{"model":"m","max_tokens":4096,
				"messages":[{"role":"user","content":[{"type":"text","text":"hi"}]}],
				"tool_choice":{"type":"tool","name":"get_weather"}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := toAnthropicRequest(tt.req)
			require.NoError(t, err)
			b, err := json.Marshal(got)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, string(b))
		})
	}
}

func TestToAnthropicRequest_Invalid(t *testing.T) {
	user := api.Message{Role: api.RoleUser, Content: api.Content{Text: "hi"}}
	tests := []struct {
		name string
		req  api.ChatRequest
	}{
		{"only a system message", api.ChatRequest{Messages: []api.Message{{Role: api.RoleSystem, Content: api.Content{Text: "x"}}}}},
		{"function role", api.ChatRequest{Messages: []api.Message{{Role: api.Role("function"), Content: api.Content{Text: "x"}}}}},
		{"tool message without id", api.ChatRequest{Messages: []api.Message{user, {Role: api.RoleTool, Content: api.Content{Text: "x"}}}}},
		{"bad tool arguments", api.ChatRequest{Messages: []api.Message{user, {Role: api.RoleAssistant, ToolCalls: []api.ToolCall{
			{ID: "c1", Function: api.FunctionCall{Name: "f", Arguments: "{not json"}},
		}}}}},
		{"bad data URL", api.ChatRequest{Messages: []api.Message{{Role: api.RoleUser, Content: api.Content{Parts: []api.ContentPart{
			{Type: api.ContentPartImageURL, ImageURL: &api.ImageURL{URL: "data:image/png,notbase64"}},
		}}}}}},
		{"unknown tool_choice", api.ChatRequest{Messages: []api.Message{user}, ToolChoice: json.RawMessage(`"sometimes"`)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := toAnthropicRequest(tt.req)
			assert.Error(t, err)
		})
	}
}

func TestChat_InvalidRequestIs400(t *testing.T) {
	// The fake server must never be called for a request we can't translate.
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("upstream should not be called")
	}))
	t.Cleanup(srv.Close)

	_, err := New("anthropic", srv.URL, "k", time.Second).Chat(context.Background(), api.ChatRequest{
		Messages: []api.Message{{Role: api.Role("function"), Content: api.Content{Text: "x"}}},
	})
	var pErr *provider.Error
	require.ErrorAs(t, err, &pErr)
	assert.Equal(t, http.StatusBadRequest, pErr.StatusCode)
}

func TestChat_UpstreamErrors(t *testing.T) {
	tests := []struct {
		name       string
		status     int
		body       string
		wantStatus int
		wantMsg    string
	}{
		{"400 keeps anthropic message", 400, `{"type":"error","error":{"type":"invalid_request_error","message":"max_tokens: too big"}}`, 400, "max_tokens: too big"},
		{"429 rate limited", 429, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`, 429, "slow down"},
		{"529 overloaded", 529, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`, 529, "Overloaded"},
		{"500 with non-JSON body falls back to status", 500, `<html>oops</html>`, 500, "500 Internal Server Error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _, _ := fakeAnthropic(t, tt.status, tt.body)
			_, err := New("anthropic", srv.URL, "k", time.Second).Chat(context.Background(), api.ChatRequest{
				Model:    "m",
				Messages: []api.Message{{Role: api.RoleUser, Content: api.Content{Text: "hi"}}},
			})
			var pErr *provider.Error
			require.ErrorAs(t, err, &pErr)
			assert.Equal(t, "anthropic", pErr.Provider)
			assert.Equal(t, tt.wantStatus, pErr.StatusCode)
			assert.Equal(t, tt.wantMsg, pErr.Message)
		})
	}
}

func TestChat_NetworkErrors(t *testing.T) {
	req := api.ChatRequest{Model: "m", Messages: []api.Message{{Role: api.RoleUser, Content: api.Content{Text: "hi"}}}}

	t.Run("client timeout", func(t *testing.T) {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			<-release // hang longer than the client timeout
		}))
		t.Cleanup(srv.Close)
		t.Cleanup(func() { close(release) }) // cleanups run last-in first-out: unblock, then close

		_, err := New("anthropic", srv.URL, "k", 50*time.Millisecond).Chat(context.Background(), req)
		require.Error(t, err)
		var pErr *provider.Error
		assert.False(t, errors.As(err, &pErr), "a network error is not an upstream HTTP error")
	})

	t.Run("cancelled context", func(t *testing.T) {
		srv, _, _ := fakeAnthropic(t, 200, `{}`)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := New("anthropic", srv.URL, "k", time.Second).Chat(ctx, req)
		assert.ErrorIs(t, err, context.Canceled)
	})

	t.Run("server is down", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()
		_, err := New("anthropic", url, "k", time.Second).Chat(context.Background(), req)
		assert.Error(t, err)
	})
}

func TestToFinishReason(t *testing.T) {
	cases := map[string]api.FinishReason{
		"end_turn":      api.FinishStop,
		"stop_sequence": api.FinishStop,
		"max_tokens":    api.FinishLength,
		"tool_use":      api.FinishToolCalls,
		"refusal":       api.FinishContentFilter,
	}
	for in, want := range cases {
		assert.Equal(t, want, toFinishReason(in), in)
	}
}

func TestNew_DefaultBaseURL(t *testing.T) {
	assert.Equal(t, DefaultBaseURL, New("anthropic", "", "k", time.Second).baseURL)
	assert.Equal(t, "http://x/v1", New("anthropic", "http://x/v1/", "k", time.Second).baseURL)
}
