package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/provider/mock"
)

// stubProvider returns whatever error or response the test gives it, and
// counts calls so tests can check a provider was (not) tried.
type stubProvider struct {
	name  string
	resp  api.ChatResponse
	err   error
	calls *int

	chunks    []api.ChatChunk
	streamErr error
}

func (s stubProvider) Name() string {
	if s.name == "" {
		return "stub"
	}
	return s.name
}
func (s stubProvider) Type() provider.Type { return "stub" }
func (s stubProvider) Chat(context.Context, api.ChatRequest) (api.ChatResponse, error) {
	if s.calls != nil {
		*s.calls++
	}
	return s.resp, s.err
}

func (s stubProvider) ChatStream(context.Context, api.ChatRequest) (provider.Stream, error) {
	if s.calls != nil {
		*s.calls++
	}
	if s.err != nil {
		return nil, s.err
	}
	return &stubStream{chunks: s.chunks, err: s.streamErr}, nil
}

type stubStream struct {
	chunks []api.ChatChunk
	err    error
}

func (s *stubStream) Next() (api.ChatChunk, error) {
	if len(s.chunks) == 0 {
		if s.err != nil {
			return api.ChatChunk{}, s.err
		}
		return api.ChatChunk{}, io.EOF
	}
	chunk := s.chunks[0]
	s.chunks = s.chunks[1:]
	return chunk, nil
}

func (s *stubStream) Close() error { return nil }

// testKey is what clients send; the server only knows its sha256 hash.
const testKey = "sk-test-key"

func hashKey(k string) string {
	sum := sha256.Sum256([]byte(k))
	return hex.EncodeToString(sum[:])
}

func newTestServer(routes map[string][]provider.Provider, opts ...OptionFunc) *Server {
	opts = append(opts, WithModelProviders(routes), WithClientKeys(map[string]string{hashKey(testKey): "test-client"}))
	return New(opts...)
}

func postChat(t *testing.T, srv *Server, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+testKey)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestChat_HappyPathWithMock(t *testing.T) {
	srv := newTestServer(map[string][]provider.Provider{"mock-model": {mock.New("mock")}})

	rec := postChat(t, srv, `{"model":"mock-model","messages":[{"role":"user","content":"hello"}]}`)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.Equal(t, "mock", rec.Header().Get("X-LLMGW-Provider"))

	var resp api.ChatResponse
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	require.Len(t, resp.Choices, 1)
	assert.Equal(t, api.RoleAssistant, resp.Choices[0].Message.Role)
	assert.Contains(t, resp.Choices[0].Message.Content.Text, "hello")
	assert.Equal(t, api.FinishStop, resp.Choices[0].FinishReason)
}

func TestChat_BadRequests(t *testing.T) {
	srv := newTestServer(map[string][]provider.Provider{"mock-model": {mock.New("mock")}})

	tests := []struct {
		name       string
		body       string
		wantStatus int
		wantMsg    string
	}{
		{"invalid JSON", `{"model":`, http.StatusBadRequest, "invalid JSON"},
		{"missing model", `{"messages":[{"role":"user","content":"hi"}]}`, http.StatusBadRequest, "model is required"},
		{"unknown model", `{"model":"nope","messages":[{"role":"user","content":"hi"}]}`, http.StatusNotFound, "not configured"},
		{"legacy function role", `{"model":"mock-model","messages":[{"role":"function","name":"f","content":"x"}]}`, http.StatusBadRequest, "use tools"},
		{"legacy function role with stream", `{"model":"mock-model","stream":true,"messages":[{"role":"function","name":"f","content":"x"}]}`, http.StatusBadRequest, "use tools"},
		{"body too large", `{"model":"mock-model","messages":[{"role":"user","content":"` + strings.Repeat("a", maxRequestBytes) + `"}]}`, http.StatusRequestEntityTooLarge, "too large"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := postChat(t, srv, tt.body)
			assert.Equal(t, tt.wantStatus, rec.Code)

			var body api.ErrorResponse
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
			assert.Equal(t, api.ErrTypeInvalidRequest, body.Error.Type)
			assert.Contains(t, body.Error.Message, tt.wantMsg)
		})
	}
}

func TestChat_UpstreamErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
	}{
		{"upstream 400 is passed through", &provider.Error{Provider: "stub", StatusCode: 400, Message: "bad"}, http.StatusBadRequest},
		{"upstream 429 is passed through", &provider.Error{Provider: "stub", StatusCode: 429, Message: "slow down"}, http.StatusTooManyRequests},
		{"upstream 401 means our key is wrong", &provider.Error{Provider: "stub", StatusCode: 401, Message: "bad key"}, http.StatusBadGateway},
		{"upstream 503", &provider.Error{Provider: "stub", StatusCode: 503, Message: "down"}, http.StatusBadGateway},
		{"network error", errors.New("connection refused"), http.StatusBadGateway},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := newTestServer(map[string][]provider.Provider{"m": {stubProvider{err: tt.err}}})

			rec := postChat(t, srv, `{"model":"m","messages":[{"role":"user","content":"hi"}]}`)

			assert.Equal(t, tt.wantStatus, rec.Code)
			var body api.ErrorResponse
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
			assert.Equal(t, api.ErrTypeUpstream, body.Error.Type)
			assert.NotEmpty(t, body.Error.Message)
		})
	}
}

func TestUpstreamStatus(t *testing.T) {
	perr := func(code int) error { return &provider.Error{Provider: "p", StatusCode: code} }

	tests := []struct {
		name string
		err  error
		want int
	}{
		{"plain error", errors.New("boom"), http.StatusBadGateway},
		{"context deadline", context.DeadlineExceeded, http.StatusBadGateway},
		{"400", perr(400), 400},
		{"404", perr(404), 404},
		{"429", perr(429), 429},
		{"401", perr(401), http.StatusBadGateway},
		{"402", perr(402), http.StatusBadGateway},
		{"403", perr(403), http.StatusBadGateway},
		{"500", perr(500), http.StatusBadGateway},
		{"529", perr(529), http.StatusBadGateway},
		{"wrapped 422", fmt.Errorf("openai: %w", perr(422)), 422},
		// A value (not a pointer) does not match *provider.Error: this is the bug
		// we fixed in openai.go, kept here so it doesn't come back silently.
		{"value instead of pointer", provider.Error{StatusCode: 400}, http.StatusBadGateway},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, upstreamStatus(tt.err))
		})
	}
}

func BenchmarkChatHandler(b *testing.B) {
	srv := newTestServer(map[string][]provider.Provider{"mock-model": {mock.New("mock")}}, WithLogger(slog.New(slog.DiscardHandler)))

	for b.Loop() {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"mock-model","messages":[{"role":"user","content":"hello"}]}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+testKey)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
	}
}
