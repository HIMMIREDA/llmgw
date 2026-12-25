package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

var okResp = api.ChatResponse{ID: "ok", Choices: []api.Choice{{Message: api.Message{Role: api.RoleAssistant, Content: api.Content{Text: "hi"}}}}}

func perr(code int) error {
	return &provider.Error{Provider: "p", StatusCode: code, Message: "upstream says no"}
}

func TestFallback(t *testing.T) {
	tests := []struct {
		name         string
		firstErr     error
		secondErr    error
		wantStatus   int
		wantProvider string
		wantAttempts string
		wantSecond   int // how many times the second provider is called
	}{
		{"first ok, second never called", nil, nil, 200, "first", "1", 0},
		{"503 then ok", perr(503), nil, 200, "second", "2", 1},
		{"429 then ok", perr(429), nil, 200, "second", "2", 1},
		{"401 then ok (first key broken)", perr(401), nil, 200, "second", "2", 1},
		{"402 then ok (first out of credits)", perr(402), nil, 200, "second", "2", 1},
		{"all fail, last is 402: gateway problem", perr(503), perr(402), 502, "second", "2", 1},
		{"network error then ok", errors.New("connection refused"), nil, 200, "second", "2", 1},
		{"provider timeout then ok", context.DeadlineExceeded, nil, 200, "second", "2", 1},
		{"400 stops: same request fails everywhere", perr(400), nil, 400, "first", "1", 0},
		{"all fail: last error wins", perr(503), errors.New("connection refused"), 502, "second", "2", 1},
		{"all fail with 429: passed through", perr(503), perr(429), 429, "second", "2", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var firstCalls, secondCalls int
			first := stubProvider{name: "first", resp: okResp, err: tt.firstErr, calls: &firstCalls}
			second := stubProvider{name: "second", resp: okResp, err: tt.secondErr, calls: &secondCalls}
			srv := newTestServer(map[string][]provider.Provider{"m": {first, second}})

			rec := postChat(t, srv, `{"model":"m","messages":[{"role":"user","content":"hi"}]}`)

			assert.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			assert.Equal(t, tt.wantProvider, rec.Header().Get("X-LLMGW-Provider"))
			assert.Equal(t, tt.wantAttempts, rec.Header().Get("X-LLMGW-Attempts"))
			assert.Equal(t, 1, firstCalls)
			assert.Equal(t, tt.wantSecond, secondCalls)
		})
	}
}

func TestFallbackStopsWhenClientIsGone(t *testing.T) {
	var secondCalls int
	ctx, cancel := context.WithCancel(context.Background())
	// The first provider fails *and* the client hangs up while it's running.
	first := cancelingProvider{cancel: cancel, calls: new(int)}
	second := stubProvider{name: "second", resp: okResp, calls: &secondCalls}
	srv := newTestServer(map[string][]provider.Provider{"m": {first, second}})

	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer "+testKey)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	require.Equal(t, 1, *first.calls, "the first provider must have been reached (not a 401)")

	assert.Equal(t, 0, secondCalls, "nobody is waiting: don't spend money on the next provider")
}

// cancelingProvider simulates the client disconnecting mid-call: it cancels
// the request context and fails with a retryable error.
type cancelingProvider struct {
	cancel context.CancelFunc
	calls  *int
}

func (c cancelingProvider) Name() string        { return "first" }
func (c cancelingProvider) Type() provider.Type { return "stub" }
func (c cancelingProvider) Chat(context.Context, api.ChatRequest) (api.ChatResponse, error) {
	*c.calls++
	c.cancel()
	return api.ChatResponse{}, perr(503)
}

func (c cancelingProvider) ChatStream(context.Context, api.ChatRequest) (provider.Stream, error) {
	*c.calls++
	c.cancel()
	return nil, perr(503)
}

func TestIsRetryable(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"network error", errors.New("dial tcp: connection refused"), true},
		{"provider timeout (deadline)", context.DeadlineExceeded, true},
		{"client cancelled", context.Canceled, false},
		{"wrapped cancel", errors.Join(errors.New("openai"), context.Canceled), false},
		{"400", perr(400), false},
		{"404", perr(404), false},
		{"422", perr(422), false},
		{"401", perr(401), true},
		{"402 out of credits", perr(402), true},
		{"403", perr(403), true},
		{"408", perr(408), true},
		{"429", perr(429), true},
		{"500", perr(500), true},
		{"503", perr(503), true},
		{"529 overloaded", perr(529), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, provider.IsRetryable(tt.err))
		})
	}
}

// A real http.Client timeout: the error Go returns matches
// context.DeadlineExceeded, and it must still be retryable.
func TestIsRetryable_RealClientTimeout(t *testing.T) {
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(upstream.Close)
	t.Cleanup(func() { close(release) }) // LIFO: unblock the handler before Close

	client := &http.Client{Timeout: 50 * time.Millisecond}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, upstream.URL, nil)
	require.NoError(t, err)
	resp, err := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err)
	assert.ErrorIs(t, err, context.DeadlineExceeded)
	assert.True(t, provider.IsRetryable(err))
}

func TestFallbackWarnLogsCarryRequestID(t *testing.T) {
	var logs bytes.Buffer
	first := stubProvider{name: "first", err: perr(503)}
	second := stubProvider{name: "second", resp: okResp}
	srv := New(
		WithModelProviders(map[string][]provider.Provider{"m": {first, second}}),
		WithClientKeys(map[string]string{hashKey(testKey): "test-client"}),
		WithLogger(slog.New(slog.NewJSONHandler(&logs, nil))),
	)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer "+testKey)
	req.Header.Set("X-Request-ID", "req-7")
	srv.ServeHTTP(httptest.NewRecorder(), req)

	var warn string
	for _, line := range strings.Split(logs.String(), "\n") {
		if strings.Contains(line, `"msg":"provider failed"`) {
			warn = line
		}
	}
	require.NotEmpty(t, warn)
	assert.Contains(t, warn, `"request_id":"req-7"`)
}
