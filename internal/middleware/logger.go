package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/httpx"
)

// Shared by pointer: Auth runs with a derived context that Logging never sees.
type logInfo struct {
	client string
}

type statusRecorder struct {
	w          http.ResponseWriter
	statusCode int
	bytes      int
}

func (sr *statusRecorder) Header() http.Header {
	return sr.w.Header()
}

func (sr *statusRecorder) Write(b []byte) (int, error) {
	if sr.statusCode == 0 {
		sr.statusCode = http.StatusOK
	}
	n, err := sr.w.Write(b)
	sr.bytes += n
	return n, err
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter { return sr.w }

func (sr *statusRecorder) WriteHeader(statusCode int) {
	sr.statusCode = statusCode
	sr.w.WriteHeader(statusCode)
}

func Logging(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sr := &statusRecorder{w: w}
			var lg logInfo
			ctx := context.WithValue(r.Context(), logInfoKey, &lg)
			next.ServeHTTP(sr, r.WithContext(ctx))
			if sr.statusCode == 0 {
				sr.statusCode = http.StatusOK
			}
			logger.Info("request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", sr.statusCode,
				"bytes", sr.bytes,
				"duration_ms", time.Since(start).Milliseconds(),
				"provider", w.Header().Get(httpx.ProviderHeader),
				"client", lg.client,
				"request_id", RequestID(r.Context()),
			)
		})
	}
}
