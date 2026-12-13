package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func hashKey(k string) string {
	sum := sha256.Sum256([]byte(k))
	return hex.EncodeToString(sum[:])
}

func teapot(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusTeapot)
	_, _ = w.Write([]byte("short and stout"))
}

func TestAuthPutsClientNameInContext(t *testing.T) {
	var got string
	h := Auth(map[string]string{hashKey("k1"): "alice"})(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = ClientName(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer k1")
	rec := httptest.NewRecorder()

	h.ServeHTTP(rec, req) // Auth alone, without Logging in front: must not panic

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "alice", got)
}

func TestRequestID(t *testing.T) {
	var inCtx string
	h := WithRequestID()(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		inCtx = RequestID(r.Context())
	}))

	t.Run("generated when missing", func(t *testing.T) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		id := rec.Header().Get("X-Request-ID")
		assert.NotEmpty(t, id)
		assert.Equal(t, id, inCtx, "same id in the response and in the context")
	})
	t.Run("caller's id is reused", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Request-ID", "abc-123")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		assert.Equal(t, "abc-123", rec.Header().Get("X-Request-ID"))
	})
	t.Run("absurdly long id is replaced", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Request-ID", strings.Repeat("x", 500))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		assert.LessOrEqual(t, len(rec.Header().Get("X-Request-ID")), maxRequestIDLen)
	})
}

func TestLogging(t *testing.T) {
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))

	// Same order as the server: RequestID -> Logging -> Auth -> handler.
	var downstreamID string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		downstreamID = RequestID(r.Context())
		teapot(w, r)
	})
	h := WithRequestID()(Logging(logger)(Auth(map[string]string{hashKey("k1"): "alice"})(handler)))

	req := httptest.NewRequest(http.MethodPost, "/v1/x", nil)
	req.Header.Set("Authorization", "Bearer k1")
	req.Header.Set("X-Request-ID", "req-42")
	h.ServeHTTP(httptest.NewRecorder(), req)

	out := logs.String()
	assert.Contains(t, out, `"status":418`)
	assert.Contains(t, out, `"bytes":15`)
	assert.Contains(t, out, `"client":"alice"`)
	assert.Contains(t, out, `"request_id":"req-42"`)
	assert.Contains(t, out, `"path":"/v1/x"`)
	assert.Equal(t, "req-42", downstreamID, "Logging must not hide the request id from handlers")
}

func TestLoggingDefaultsTo200(t *testing.T) {
	var logs bytes.Buffer
	h := Logging(slog.New(slog.NewJSONHandler(&logs, nil)))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok")) // no WriteHeader call
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Contains(t, logs.String(), `"status":200`)
}

func TestLoggingRecords401(t *testing.T) {
	var logs bytes.Buffer
	h := Logging(slog.New(slog.NewJSONHandler(&logs, nil)))(Auth(map[string]string{hashKey("k1"): "alice"})(http.HandlerFunc(teapot)))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	assert.Contains(t, logs.String(), `"status":401`)
	assert.Contains(t, logs.String(), `"client":""`)
}
