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

func Logging(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sr := &httpx.StatusRecorder{W: w}
			var lg logInfo
			ctx := context.WithValue(r.Context(), logInfoKey, &lg)
			next.ServeHTTP(sr, r.WithContext(ctx))
			if sr.StatusCode == 0 {
				sr.StatusCode = http.StatusOK
			}
			logger.Info("request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", sr.StatusCode,
				"bytes", sr.Bytes,
				"duration_ms", time.Since(start).Milliseconds(),
				"provider", w.Header().Get(httpx.ProviderHeader),
				"client", lg.client,
				"request_id", RequestID(r.Context()),
			)
		})
	}
}
