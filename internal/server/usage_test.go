package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/usage"
	"github.com/HIMMIREDA/llmgw/internal/usage/recorder"
)

type fakeUsageStore struct {
	mu         sync.Mutex
	events     []usage.Event
	summary    []usage.ModelUsage
	summaryErr error
	gotClient  string
	gotFrom    time.Time
	gotTo      time.Time
}

func (f *fakeUsageStore) Record(_ context.Context, e usage.Event) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, e)
	return nil
}

func (f *fakeUsageStore) Summary(_ context.Context, client string, from, to time.Time) ([]usage.ModelUsage, error) {
	f.gotClient, f.gotFrom, f.gotTo = client, from, to
	return f.summary, f.summaryErr
}

func (f *fakeUsageStore) recorded() []usage.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]usage.Event(nil), f.events...)
}

var usageNow = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func newUsageServer(t *testing.T, store *fakeUsageStore, providers []provider.Provider, extra ...OptionFunc) (*Server, *recorder.AsyncRecorder) {
	t.Helper()
	rec := recorder.NewAsyncRecorder(store, slog.New(slog.NewTextHandler(io.Discard, nil)), 100, 1)
	t.Cleanup(rec.Close)
	opts := []OptionFunc{
		WithModelProviders(map[string][]provider.Provider{"m": providers}),
		WithClientKeys(map[string]string{hashKey(testKey): "test-client", hashKey(otherKey): "other-client"}),
		WithUsageStore(store),
		WithUsageRecorder(rec),
		WithPrices(usage.Prices{
			"first":  {"m": {Input: 1, Output: 2}},
			"second": {"m": {Input: 10, Output: 20}},
		}),
	}
	srv := New(append(opts, extra...)...)
	srv.now = func() time.Time { return usageNow }
	return srv, rec
}

func usageProvider(name string, calls *int, err error) stubProvider {
	return stubProvider{
		name:  name,
		calls: calls,
		err:   err,
		resp: api.ChatResponse{
			ID:    "chatcmpl-1",
			Model: "m",
			Choices: []api.Choice{{
				Message:      api.Message{Role: api.RoleAssistant, Content: api.Content{Text: "hello"}},
				FinishReason: api.FinishStop,
			}},
			Usage: api.Usage{PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500},
		},
	}
}

func getUsage(t *testing.T, srv *Server, key, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/v1/usage"+query, nil)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestUsage_SuccessIsRecorded(t *testing.T) {
	store := &fakeUsageStore{}
	srv, rec := newUsageServer(t, store, []provider.Provider{usageProvider("first", nil, nil)})

	resp := postChatWith(t, srv, testKey, map[string]string{"X-Request-ID": "req-1"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	rec.Close()

	events := store.recorded()
	require.Len(t, events, 1)
	e := events[0]
	assert.Equal(t, "req-1", e.RequestID)
	assert.Equal(t, "test-client", e.Client)
	assert.Equal(t, "m", e.Model)
	assert.Equal(t, "first", e.Provider)
	assert.Equal(t, 1000, e.PromptTokens)
	assert.Equal(t, 500, e.CompletionTokens)
	assert.InDelta(t, 0.002, e.CostUSD, 1e-12)
	assert.False(t, e.Cached)
}

func TestUsage_FallbackRecordsTheProviderThatAnswered(t *testing.T) {
	store := &fakeUsageStore{}
	failing := usageProvider("first", nil, &provider.Error{Provider: "first", StatusCode: 503, Message: "down"})
	srv, rec := newUsageServer(t, store, []provider.Provider{failing, usageProvider("second", nil, nil)})

	resp := postChatWith(t, srv, testKey, nil)
	require.Equal(t, http.StatusOK, resp.Code)
	rec.Close()

	events := store.recorded()
	require.Len(t, events, 1)
	assert.Equal(t, "second", events[0].Provider)
	assert.InDelta(t, 0.02, events[0].CostUSD, 1e-12)
}

func TestUsage_ErrorsAreNotRecorded(t *testing.T) {
	store := &fakeUsageStore{}
	failing := usageProvider("first", nil, &provider.Error{Provider: "first", StatusCode: 400, Message: "bad"})
	srv, rec := newUsageServer(t, store, []provider.Provider{failing})

	resp := postChatWith(t, srv, testKey, nil)
	require.Equal(t, http.StatusBadRequest, resp.Code)
	rec.Close()

	assert.Empty(t, store.recorded())
}

func TestUsage_CacheHitIsRecordedAsFree(t *testing.T) {
	store := &fakeUsageStore{}
	calls := 0
	srv, rec := newUsageServer(t, store, []provider.Provider{usageProvider("first", &calls, nil)}, WithCache(newFakeCache(), time.Hour))

	postChatWith(t, srv, testKey, nil)
	hit := postChatWith(t, srv, testKey, nil)
	require.Equal(t, "HIT", hit.Header().Get("X-LLMGW-Cache"))
	rec.Close()

	events := store.recorded()
	require.Len(t, events, 2)
	assert.Equal(t, 1, calls)
	cached := events[1]
	assert.Equal(t, usage.ProviderCache, cached.Provider)
	assert.True(t, cached.Cached)
	assert.Zero(t, cached.CostUSD)
	assert.Equal(t, 1000, cached.PromptTokens)
	assert.Equal(t, 500, cached.CompletionTokens)
}

func TestUsage_NoRecorderDoesNotPanic(t *testing.T) {
	srv := newCachedServer(okProvider(nil), nil)

	resp := postChatWith(t, srv, testKey, nil)
	assert.Equal(t, http.StatusOK, resp.Code)
}

func TestGetUsage_DefaultWindowAndTotals(t *testing.T) {
	store := &fakeUsageStore{summary: []usage.ModelUsage{
		{Model: "m", Provider: "first", Requests: 2, PromptTokens: 2000, CompletionTokens: 1000, CostUSD: 0.004},
		{Model: "m", Provider: usage.ProviderCache, Requests: 1, CachedRequests: 1, PromptTokens: 1000, CompletionTokens: 500},
		{Model: "m", Provider: "second", Requests: 1, PromptTokens: 1000, CompletionTokens: 500, CostUSD: 0.02},
	}}
	srv, _ := newUsageServer(t, store, []provider.Provider{usageProvider("first", nil, nil)})

	resp := getUsage(t, srv, testKey, "")
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

	assert.Equal(t, "test-client", store.gotClient)
	assert.Equal(t, usageNow, store.gotTo)
	assert.Equal(t, usageNow.Add(-30*24*time.Hour), store.gotFrom)

	var body api.UsageResponse
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
	assert.Equal(t, "test-client", body.Client)
	assert.InDelta(t, 0.024, body.TotalCostUSD, 1e-12)
	require.Len(t, body.Models, 3)
	assert.Equal(t, usage.ProviderCache, body.Models[1].Provider)
	assert.Equal(t, 1, body.Models[1].CachedRequests)
}

func TestGetUsage_EmptyIsAnEmptyList(t *testing.T) {
	srv, _ := newUsageServer(t, &fakeUsageStore{}, []provider.Provider{usageProvider("first", nil, nil)})

	resp := getUsage(t, srv, testKey, "")
	require.Equal(t, http.StatusOK, resp.Code)
	assert.JSONEq(t, `[]`, string(mustField(t, resp.Body.Bytes(), "models")))
}

func TestGetUsage_ExplicitRange(t *testing.T) {
	store := &fakeUsageStore{}
	srv, _ := newUsageServer(t, store, []provider.Provider{usageProvider("first", nil, nil)})

	resp := getUsage(t, srv, testKey, "?from=2026-12-01T00:00:00Z&to=2026-12-02T00:00:00%2B01:00")
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), store.gotFrom)
	assert.Equal(t, time.Date(2026, 12, 1, 23, 0, 0, 0, time.UTC), store.gotTo)
}

func TestGetUsage_OnlyOwnClient(t *testing.T) {
	store := &fakeUsageStore{}
	srv, _ := newUsageServer(t, store, []provider.Provider{usageProvider("first", nil, nil)})

	resp := getUsage(t, srv, otherKey, "?client=test-client")
	require.Equal(t, http.StatusOK, resp.Code)
	assert.Equal(t, "other-client", store.gotClient)
}

func TestGetUsage_Errors(t *testing.T) {
	tests := []struct {
		name       string
		key        string
		query      string
		storeErr   error
		noStore    bool
		wantStatus int
	}{
		{"no api key", "", "", nil, false, http.StatusUnauthorized},
		{"bad from", testKey, "?from=yesterday", nil, false, http.StatusBadRequest},
		{"bad to", testKey, "?to=2026-12-01", nil, false, http.StatusBadRequest},
		{"from equals to", testKey, "?from=2026-12-01T00:00:00Z&to=2026-12-01T00:00:00Z", nil, false, http.StatusBadRequest},
		{"from after to", testKey, "?from=2026-12-02T00:00:00Z&to=2026-12-01T00:00:00Z", nil, false, http.StatusBadRequest},
		{"store fails", testKey, "", errors.New("db down"), false, http.StatusInternalServerError},
		{"usage disabled", testKey, "", nil, true, http.StatusServiceUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var srv *Server
			if tt.noStore {
				srv = newCachedServer(okProvider(nil), nil)
			} else {
				srv, _ = newUsageServer(t, &fakeUsageStore{summaryErr: tt.storeErr}, []provider.Provider{usageProvider("first", nil, nil)})
			}

			resp := getUsage(t, srv, tt.key, tt.query)

			assert.Equal(t, tt.wantStatus, resp.Code)
			var body api.ErrorResponse
			require.NoError(t, json.NewDecoder(resp.Body).Decode(&body))
			assert.NotEmpty(t, body.Error.Message)
			assert.NotContains(t, body.Error.Message, "db down")
		})
	}
}

func mustField(t *testing.T, body []byte, field string) json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(body, &m))
	return m[field]
}
