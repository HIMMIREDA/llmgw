package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/provider/mock"
)

func TestAuthOnChatRoute(t *testing.T) {
	srv := newTestServer(map[string][]provider.Provider{"mock-model": {mock.New("mock")}})
	body := `{"model":"mock-model","messages":[{"role":"user","content":"hi"}]}`

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{"valid key", "Bearer " + testKey, http.StatusOK},
		{"no header", "", http.StatusUnauthorized},
		{"wrong key", "Bearer sk-nope", http.StatusUnauthorized},
		{"missing Bearer prefix", testKey, http.StatusUnauthorized},
		{"empty token", "Bearer ", http.StatusUnauthorized},
		// The config holds the hash; sending the hash itself must not work.
		{"sending the hash instead of the key", "Bearer " + hashKey(testKey), http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(body))
			if tt.authHeader != "" {
				req.Header.Set("Authorization", tt.authHeader)
			}
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			assert.NotEmpty(t, rec.Header().Get("X-Request-ID"), "every response carries a request id")
			if tt.wantStatus == http.StatusUnauthorized {
				assert.Contains(t, rec.Body.String(), `"code":"invalid_api_key"`)
			}
		})
	}
}

func TestHealthzIsPublic(t *testing.T) {
	srv := newTestServer(nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestNoKeysConfiguredRejectsEverything(t *testing.T) {
	srv := New(WithModelProviders(map[string][]provider.Provider{"mock-model": {mock.New("mock")}}))
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{}`))
	req.Header.Set("Authorization", "Bearer anything")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}
