package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/httpx"
)

const invalidAPIKeyCode = "invalid_api_key"

// A plain map lookup is safe against timing attacks: the attacker can't choose
// the hash being compared, so they can't learn it byte by byte.
func Auth(keys map[string]string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			authHeader := r.Header.Get("Authorization")
			key, ok := strings.CutPrefix(strings.TrimSpace(authHeader), "Bearer ")
			if len(keys) == 0 || !ok || key == "" {
				httpx.WriteError(w, http.StatusUnauthorized, api.ErrTypeInvalidRequest, "api key is invalid", invalidAPIKeyCode)
				return
			}
			sum := sha256.Sum256([]byte(key))
			h := hex.EncodeToString(sum[:])
			if _, ok := keys[h]; !ok {
				httpx.WriteError(w, http.StatusUnauthorized, api.ErrTypeInvalidRequest, "api key is invalid", invalidAPIKeyCode)
				return
			}
			if info, ok := r.Context().Value(logInfoKey).(*logInfo); ok {
				info.client = keys[h]
			}
			ctx := context.WithValue(r.Context(), clientNameKey, keys[h])

			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
