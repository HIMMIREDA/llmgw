package middleware

import (
	"context"
	"crypto/rand"
	"net/http"

	"github.com/HIMMIREDA/llmgw/internal/httpx"
)

const maxRequestIDLen = 128

func WithRequestID() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Capped: the id ends up in every log line.
			requestID := r.Header.Get(httpx.RequestIDHeader)
			if requestID == "" || len(requestID) > maxRequestIDLen {
				requestID = rand.Text()
			}
			ctx := context.WithValue(r.Context(), requestIDKey, requestID)
			w.Header().Set(httpx.RequestIDHeader, requestID)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
