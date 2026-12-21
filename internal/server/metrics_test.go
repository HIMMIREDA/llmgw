package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/metric"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/provider/mock"
)

func newMetricsServer(routes map[string][]provider.Provider) (*Server, *metric.Metrics) {
	reg := prometheus.NewRegistry()
	m := metric.New(reg)
	srv := New(
		WithModelProviders(routes),
		WithClientKeys(map[string]string{hashKey(testKey): "test-client"}),
		WithMetrics(reg, m),
	)
	return srv, m
}

func getMetrics(t *testing.T, srv *Server) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	return rec
}

func TestMetricsEndpoint_IsPublicAndExposesGatewayMetrics(t *testing.T) {
	srv, _ := newMetricsServer(map[string][]provider.Provider{"mock-model": {mock.New("mock")}})
	postChat(t, srv, `{"model":"mock-model","messages":[{"role":"user","content":"hello"}]}`)

	rec := getMetrics(t, srv)

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()
	assert.Contains(t, body, `llmgw_http_requests_total{method="POST",route="/v1/chat/completions",status="200"} 1`)
	assert.Contains(t, body, "llmgw_http_requests_in_flight")
	assert.Contains(t, body, "llmgw_usage_events_dropped_total 0")
}

func TestMetricsEndpoint_WorksWithDefaultMetrics(t *testing.T) {
	srv := New()

	rec := getMetrics(t, srv)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), "llmgw_http_requests_in_flight")
}

func TestMetricsEndpoint_RejectsPost(t *testing.T) {
	srv, _ := newMetricsServer(nil)
	rec := httptest.NewRecorder()

	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/metrics", nil))

	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}

func TestFallbacksTotal(t *testing.T) {
	tests := []struct {
		name      string
		firstErr  error
		secondErr error
		want      float64
	}{
		{"first provider ok", nil, nil, 0},
		{"one fallback", perr(503), nil, 1},
		{"non retryable error does not fall back", perr(400), nil, 0},
		{"all fail", perr(503), perr(503), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			first := stubProvider{name: "first", resp: okResp, err: tt.firstErr}
			second := stubProvider{name: "second", resp: okResp, err: tt.secondErr}
			srv, m := newMetricsServer(map[string][]provider.Provider{"m": {first, second}})

			postChat(t, srv, `{"model":"m","messages":[{"role":"user","content":"hi"}]}`)

			assert.Equal(t, tt.want, testutil.ToFloat64(m.FallbacksTotal.WithLabelValues("m")))
		})
	}
}

func TestChat_WithoutUsageRecorderDoesNotPanic(t *testing.T) {
	srv := newTestServer(map[string][]provider.Provider{"mock-model": {mock.New("mock")}})

	rec := postChat(t, srv, `{"model":"mock-model","messages":[{"role":"user","content":"hello"}]}`)

	assert.Equal(t, http.StatusOK, rec.Code)
}
