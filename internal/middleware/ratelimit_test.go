package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/ratelimit"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
)

type stubLimiter struct {
	ok         bool
	retryAfter time.Duration
	err        error
	gotClient  string
}

func (s *stubLimiter) Allow(_ context.Context, client string) (bool, time.Duration, error) {
	s.gotClient = client
	return s.ok, s.retryAfter, s.err
}

func serveRateLimited(t *testing.T, l *stubLimiter, logs *bytes.Buffer) (*httptest.ResponseRecorder, bool) {
	t.Helper()
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})
	logger := slog.New(slog.NewJSONHandler(logs, nil))

	var h http.Handler
	if l == nil {
		h = RateLimit(nil, logger)(next)
	} else {
		h = RateLimit(l, logger)(next)
	}

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req = req.WithContext(context.WithValue(req.Context(), clientNameKey, "alice"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, called
}

func TestRateLimit_Allowed(t *testing.T) {
	l := &stubLimiter{ok: true}

	rec, called := serveRateLimited(t, l, &bytes.Buffer{})

	assert.True(t, called)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "alice", l.gotClient)
	assert.Empty(t, rec.Header().Get("Retry-After"))
}

func TestRateLimit_Denied(t *testing.T) {
	tests := []struct {
		retryAfter time.Duration
		want       string
	}{
		{10 * time.Second, "10"},
		{9100 * time.Millisecond, "10"},
		{200 * time.Millisecond, "1"},
		{0, "1"},
	}
	for _, tt := range tests {
		t.Run(tt.retryAfter.String(), func(t *testing.T) {
			rec, called := serveRateLimited(t, &stubLimiter{retryAfter: tt.retryAfter}, &bytes.Buffer{})

			assert.False(t, called)
			assert.Equal(t, http.StatusTooManyRequests, rec.Code)
			assert.Equal(t, tt.want, rec.Header().Get("Retry-After"))

			var body api.ErrorResponse
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&body))
			assert.Equal(t, api.ErrTypeRateLimit, body.Error.Type)
			assert.Equal(t, "rate_limit_exceeded", body.Error.Code)
		})
	}
}

func TestRateLimit_FailsOpen(t *testing.T) {
	var logs bytes.Buffer
	l := &stubLimiter{err: errors.New("redis: connection refused")}

	rec, called := serveRateLimited(t, l, &logs)

	assert.True(t, called)
	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, logs.String(), `"level":"WARN"`)
	assert.Contains(t, logs.String(), "connection refused")
}

func TestRateLimit_NilLimiterAllowsEverything(t *testing.T) {
	rec, called := serveRateLimited(t, nil, &bytes.Buffer{})

	assert.True(t, called)
	assert.Equal(t, http.StatusOK, rec.Code)
}

func BenchmarkRateLimit_Allow(b *testing.B) {
	limits := make(map[string]ratelimit.Limit)
	client := "alice"
	limits[client] = ratelimit.Limit{
		PerSecond: 1_000_000,
		Burst:     1_000_000,
	}
	rateLimiter := ratelimit.NewInMemoryLimiter(limits)

	for b.Loop() {
		_, _, _ = rateLimiter.Allow(context.Background(), client)
	}
}
