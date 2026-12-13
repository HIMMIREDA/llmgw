package middleware

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/httpx"
	"github.com/HIMMIREDA/llmgw/internal/ratelimit"
)

func RateLimit(l ratelimit.RateLimiter, logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if l == nil {
				next.ServeHTTP(w, r)
				return
			}
			clientName := ClientName(r.Context())
			ok, retryAfter, err := l.Allow(r.Context(), clientName)
			if err != nil {
				logger.Warn("rate limiter failed, allowing request", "err", err, "client", clientName, "request_id", RequestID(r.Context()))
				next.ServeHTTP(w, r)
				return
			}
			if !ok {
				secs := max(1, int(math.Ceil(retryAfter.Seconds())))
				w.Header().Set("Retry-After", strconv.Itoa(secs))
				httpx.WriteError(w, http.StatusTooManyRequests, api.ErrTypeRateLimit, "rate limit exceeded", "rate_limit_exceeded")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
