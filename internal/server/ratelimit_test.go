package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/ratelimit"
)

func newRateLimitedServer(calls *int) *Server {
	return New(
		WithModelProviders(map[string][]provider.Provider{"m": {okProvider(calls)}}),
		WithClientKeys(map[string]string{hashKey(testKey): "test-client", hashKey(otherKey): "other-client"}),
		WithRateLimiter(ratelimit.NewInMemoryLimiter(map[string]ratelimit.Limit{"test-client": {PerSecond: 0.1, Burst: 2}})),
	)
}

func TestRateLimit_LimitedClientGets429(t *testing.T) {
	calls := 0
	srv := newRateLimitedServer(&calls)

	for range 2 {
		rec := postChatWith(t, srv, testKey, nil)
		require.Equal(t, http.StatusOK, rec.Code)
	}
	rec := postChatWith(t, srv, testKey, nil)

	assert.Equal(t, http.StatusTooManyRequests, rec.Code)
	assert.Equal(t, "10", rec.Header().Get("Retry-After"))
	assert.Equal(t, 2, calls)
}

func TestRateLimit_ClientWithoutLimitIsNotLimited(t *testing.T) {
	calls := 0
	srv := newRateLimitedServer(&calls)

	for range 5 {
		rec := postChatWith(t, srv, otherKey, nil)
		require.Equal(t, http.StatusOK, rec.Code)
	}
	assert.Equal(t, 5, calls)
}

func TestRateLimit_HealthzIsNeverLimited(t *testing.T) {
	srv := newRateLimitedServer(nil)

	for range 5 {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		require.Equal(t, http.StatusOK, rec.Code)
	}
}

func TestRateLimit_UnauthenticatedIsRejectedBeforeLimiter(t *testing.T) {
	calls := 0
	srv := newRateLimitedServer(&calls)

	for range 5 {
		rec := postChatWith(t, srv, "sk-wrong", nil)
		require.Equal(t, http.StatusUnauthorized, rec.Code)
	}
	for range 2 {
		rec := postChatWith(t, srv, testKey, nil)
		require.Equal(t, http.StatusOK, rec.Code)
	}
}
