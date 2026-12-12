package openai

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

var hiRequest = api.ChatRequest{
	Model:    "gpt-test",
	Messages: []api.Message{{Role: api.RoleUser, Content: api.Content{Text: "hi"}}},
}

func TestChat_Success(t *testing.T) {
	var gotPath, gotAuth, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"id":"chatcmpl-1","object":"chat.completion","created":1,"model":"gpt-test",
			"choices":[{"index":0,"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}],
			"usage":{"prompt_tokens":3,"completion_tokens":1,"total_tokens":4}}`))
	}))
	t.Cleanup(srv.Close)

	resp, err := New("openai", srv.URL, "sk-test", time.Second).Chat(context.Background(), hiRequest)
	require.NoError(t, err)

	assert.Equal(t, "/chat/completions", gotPath)
	assert.Equal(t, "Bearer sk-test", gotAuth)
	assert.JSONEq(t, `{"model":"gpt-test","messages":[{"role":"user","content":"hi"}]}`, gotBody)

	assert.Equal(t, "chatcmpl-1", resp.ID)
	require.Len(t, resp.Choices, 1)
	assert.Equal(t, "hello", resp.Choices[0].Message.Content.Text)
	assert.Equal(t, api.Usage{PromptTokens: 3, CompletionTokens: 1, TotalTokens: 4}, resp.Usage)
}

func TestChat_UpstreamErrors(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		wantMsg string
	}{
		{"openai error body", 400, `{"error":{"message":"bad model","type":"invalid_request_error","code":null}}`, "bad model"},
		{"rate limited", 429, `{"error":{"message":"slow down","type":"requests","code":"rate_limit_exceeded"}}`, "slow down"},
		{"non-JSON body falls back to status", 502, `<html>bad gateway</html>`, "502 Bad Gateway"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			t.Cleanup(srv.Close)

			_, err := New("openai", srv.URL, "k", time.Second).Chat(context.Background(), hiRequest)

			var perr *provider.Error
			require.ErrorAs(t, err, &perr, "must be a *provider.Error so the handler can map the status")
			assert.Equal(t, "openai", perr.Provider)
			assert.Equal(t, tt.status, perr.StatusCode)
			assert.Equal(t, tt.wantMsg, perr.Message)
		})
	}
}

func TestChat_NetworkErrors(t *testing.T) {
	t.Run("server down", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		url := srv.URL
		srv.Close()

		_, err := New("openai", url, "k", time.Second).Chat(context.Background(), hiRequest)
		require.Error(t, err)
		var perr *provider.Error
		assert.False(t, errors.As(err, &perr), "no HTTP answer, so not a provider.Error")
	})

	t.Run("timeout", func(t *testing.T) {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
		t.Cleanup(srv.Close)
		t.Cleanup(func() { close(release) }) // runs first (LIFO): unblock the handler, then close

		_, err := New("openai", srv.URL, "k", 50*time.Millisecond).Chat(context.Background(), hiRequest)
		require.Error(t, err)
	})

	t.Run("cancelled context", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		t.Cleanup(srv.Close)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := New("openai", srv.URL, "k", time.Second).Chat(ctx, hiRequest)
		assert.ErrorIs(t, err, context.Canceled)
	})

	t.Run("invalid JSON on 200", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`not json`))
		}))
		t.Cleanup(srv.Close)

		_, err := New("openai", srv.URL, "k", time.Second).Chat(context.Background(), hiRequest)
		var syntaxErr *json.SyntaxError
		assert.ErrorAs(t, err, &syntaxErr)
	})
}
