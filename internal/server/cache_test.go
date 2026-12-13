package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/httpx"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

type fakeCache struct {
	data    map[string][]byte
	ttls    map[string]time.Duration
	err     error
	getCtxs []context.Context
}

func newFakeCache() *fakeCache {
	return &fakeCache{data: map[string][]byte{}, ttls: map[string]time.Duration{}}
}

func (f *fakeCache) Get(ctx context.Context, key string) ([]byte, bool, error) {
	f.getCtxs = append(f.getCtxs, ctx)
	if f.err != nil {
		return nil, false, f.err
	}
	v, ok := f.data[key]
	return v, ok, nil
}

func (f *fakeCache) Set(_ context.Context, key string, val []byte, ttl time.Duration) error {
	if f.err != nil {
		return f.err
	}
	f.data[key] = val
	f.ttls[key] = ttl
	return nil
}

const (
	cacheChatBody = `{"model":"m","messages":[{"role":"user","content":"hi"}]}`
	otherKey      = "sk-other-key"
)

func okProvider(calls *int) stubProvider {
	return stubProvider{
		calls: calls,
		resp: api.ChatResponse{
			ID:    "chatcmpl-1",
			Model: "m",
			Choices: []api.Choice{{
				Message:      api.Message{Role: api.RoleAssistant, Content: api.Content{Text: "hello"}},
				FinishReason: api.FinishStop,
			}},
		},
	}
}

func newCachedServer(p provider.Provider, c *fakeCache) *Server {
	opts := []OptionFunc{
		WithModelProviders(map[string][]provider.Provider{"m": {p}}),
		WithClientKeys(map[string]string{hashKey(testKey): "test-client", hashKey(otherKey): "other-client"}),
	}
	if c != nil {
		opts = append(opts, WithCache(c, time.Hour))
	}
	return New(opts...)
}

func postChatWith(t *testing.T, srv *Server, key string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(cacheChatBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestCache_MissThenHit(t *testing.T) {
	calls := 0
	c := newFakeCache()
	srv := newCachedServer(okProvider(&calls), c)

	first := postChatWith(t, srv, testKey, nil)
	require.Equal(t, http.StatusOK, first.Code, first.Body.String())
	assert.Equal(t, "MISS", first.Header().Get(httpx.CacheHeader))

	second := postChatWith(t, srv, testKey, nil)
	require.Equal(t, http.StatusOK, second.Code, second.Body.String())
	assert.Equal(t, "HIT", second.Header().Get(httpx.CacheHeader))
	assert.Equal(t, "application/json", second.Header().Get("Content-Type"))

	assert.Equal(t, 1, calls)
	assert.JSONEq(t, first.Body.String(), second.Body.String())

	var resp api.ChatResponse
	require.NoError(t, json.Unmarshal(second.Body.Bytes(), &resp))
	assert.Equal(t, "hello", resp.Choices[0].Message.Content.Text)

	require.Len(t, c.ttls, 1)
	for _, ttl := range c.ttls {
		assert.Equal(t, time.Hour, ttl)
	}
}

func TestCache_NoCacheHeaderSkipsCache(t *testing.T) {
	calls := 0
	srv := newCachedServer(okProvider(&calls), newFakeCache())

	postChatWith(t, srv, testKey, nil)
	rec := postChatWith(t, srv, testKey, map[string]string{"Cache-Control": "no-cache"})

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Header().Get(httpx.CacheHeader))
	assert.Equal(t, 2, calls)
}

func TestCache_IsolatedPerClient(t *testing.T) {
	calls := 0
	c := newFakeCache()
	srv := newCachedServer(okProvider(&calls), c)

	postChatWith(t, srv, testKey, nil)
	rec := postChatWith(t, srv, otherKey, nil)

	assert.Equal(t, "MISS", rec.Header().Get(httpx.CacheHeader))
	assert.Equal(t, 2, calls)
	assert.Len(t, c.data, 2)
}

func TestCache_ErrorsAreNotStored(t *testing.T) {
	calls := 0
	c := newFakeCache()
	p := stubProvider{calls: &calls, err: &provider.Error{Provider: "stub", StatusCode: 503, Message: "down"}}
	srv := newCachedServer(p, c)

	rec := postChatWith(t, srv, testKey, nil)
	require.Equal(t, http.StatusBadGateway, rec.Code)
	assert.Empty(t, c.data)

	postChatWith(t, srv, testKey, nil)
	assert.Equal(t, 2, calls)
}

func TestCache_FailsOpen(t *testing.T) {
	calls := 0
	c := newFakeCache()
	c.err = errors.New("redis: connection refused")
	srv := newCachedServer(okProvider(&calls), c)

	for range 2 {
		rec := postChatWith(t, srv, testKey, nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		assert.Equal(t, "MISS", rec.Header().Get(httpx.CacheHeader))
	}
	assert.Equal(t, 2, calls)
}

func TestCache_GetHasATimeout(t *testing.T) {
	c := newFakeCache()
	srv := newCachedServer(okProvider(nil), c)

	postChatWith(t, srv, testKey, nil)

	require.Len(t, c.getCtxs, 1)
	deadline, ok := c.getCtxs[0].Deadline()
	require.True(t, ok)
	assert.LessOrEqual(t, time.Until(deadline), 100*time.Millisecond)
}

func TestCache_DisabledHasNoHeader(t *testing.T) {
	calls := 0
	srv := newCachedServer(okProvider(&calls), nil)

	postChatWith(t, srv, testKey, nil)
	rec := postChatWith(t, srv, testKey, nil)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, rec.Header().Get(httpx.CacheHeader))
	assert.Equal(t, 2, calls)
}
