package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestHealthz(t *testing.T) {
	srv := New(
		WithAddr("localhost:3000"),
		WithReadHeaderTimeout(5),
	)

	tests := []struct {
		name         string
		method       string
		targetStatus int
		checkBody    bool
	}{
		{"get returns OK", http.MethodGet, http.StatusOK, true},
		{"post not allowed", http.MethodPost, http.StatusMethodNotAllowed, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(tt.method, "/healthz", nil)
			rec := httptest.NewRecorder()
			srv.ServeHTTP(rec, req)
			assert.Equal(t, tt.targetStatus, rec.Code)
			if tt.checkBody {
				var body struct {
					Status string `json:"status"`
				}
				if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
					t.Fatalf("decode body: %v", err)
				}
				assert.Equal(t, "ok", body.Status)
				assert.Equal(t, "application/json; charset=utf-8", rec.Header().Get("Content-Type"))
			}
		})

	}
}
