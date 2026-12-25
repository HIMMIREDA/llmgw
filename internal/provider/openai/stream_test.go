package openai

import (
	"context"
	"encoding/json"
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

func openStream(t *testing.T, body string) (provider.Stream, *api.ChatRequest) {
	t.Helper()
	var got api.ChatRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	stream, err := New("openai", srv.URL, "k", time.Second).ChatStream(context.Background(), hiRequest)
	require.NoError(t, err)
	t.Cleanup(func() { _ = stream.Close() })
	return stream, &got
}

func TestChatStream_Success(t *testing.T) {
	stream, got := openStream(t, `data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"gpt-test","choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"},"finish_reason":null}],"usage":null}

: keep-alive

data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"gpt-test","choices":[{"index":0,"delta":{"content":"lo"},"finish_reason":"stop"}]}

data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"gpt-test","choices":[],"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}

data: [DONE]

`)

	first, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, api.RoleAssistant, *first.Choices[0].Delta.Role)
	assert.Equal(t, "Hel", *first.Choices[0].Delta.Content)
	assert.Nil(t, first.Choices[0].FinishReason)
	assert.Nil(t, first.Usage)

	second, err := stream.Next()
	require.NoError(t, err)
	assert.Equal(t, "lo", *second.Choices[0].Delta.Content)
	assert.Equal(t, api.FinishStop, *second.Choices[0].FinishReason)

	last, err := stream.Next()
	require.NoError(t, err)
	assert.Empty(t, last.Choices)
	assert.Equal(t, &api.Usage{PromptTokens: 3, CompletionTokens: 1, TotalTokens: 4}, last.Usage)

	_, err = stream.Next()
	assert.ErrorIs(t, err, io.EOF)

	assert.True(t, got.Stream)
	assert.Equal(t, &api.StreamOptions{IncludeUsage: true}, got.StreamOptions)
	assert.Nil(t, hiRequest.StreamOptions)
}

func TestChatStream_Broken(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		wantErr string
	}{
		{"cut before DONE", "", "unexpected EOF"},
		{"bad JSON", "data: {\"id\":\n\n", "decode chunk"},
		{"error event", "data: {\"error\":{\"message\":\"overloaded\",\"code\":503}}\n\n", "overloaded"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stream, _ := openStream(t, tt.body)

			_, err := stream.Next()

			require.ErrorContains(t, err, tt.wantErr)
			assert.NotErrorIs(t, err, io.EOF)
			assert.True(t, provider.IsRetryable(err))
		})
	}
}

func TestChatStream_UpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, `{"error":{"message":"slow down"}}`)
	}))
	t.Cleanup(srv.Close)

	stream, err := New("openai", srv.URL, "k", time.Second).ChatStream(context.Background(), hiRequest)

	assert.Nil(t, stream)
	var perr *provider.Error
	require.ErrorAs(t, err, &perr)
	assert.Equal(t, http.StatusTooManyRequests, perr.StatusCode)
	assert.Equal(t, "slow down", perr.Message)
}
