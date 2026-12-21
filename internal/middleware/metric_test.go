package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"

	"github.com/HIMMIREDA/llmgw/internal/metric"
)

func newMetrics() *metric.Metrics {
	return metric.New(prometheus.NewRegistry())
}

func serveWithMetrics(m *metric.Metrics, h http.HandlerFunc, method, path string) {
	handler := MetricRecord([]string{"/healthz", "/v1/chat/completions"}, m)(h)
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, path, nil))
}

func TestMetricRecord_CountsKnownRouteWithStatus(t *testing.T) {
	m := newMetrics()

	serveWithMetrics(m, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}, http.MethodPost, "/v1/chat/completions")

	assert.Equal(t, 1.0, testutil.ToFloat64(m.HttpRequestsTotal.WithLabelValues("/v1/chat/completions", "POST", "429")))
	assert.Equal(t, 1, testutil.CollectAndCount(m.HttpRequestDurationSeconds))
}

func TestMetricRecord_DefaultsToStatus200(t *testing.T) {
	m := newMetrics()

	serveWithMetrics(m, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}, http.MethodGet, "/healthz")
	serveWithMetrics(m, func(http.ResponseWriter, *http.Request) {}, http.MethodGet, "/healthz")

	assert.Equal(t, 2.0, testutil.ToFloat64(m.HttpRequestsTotal.WithLabelValues("/healthz", "GET", "200")))
}

func TestMetricRecord_UnknownPathsShareOneLabel(t *testing.T) {
	m := newMetrics()
	notFound := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }

	for _, p := range []string{"/a", "/b", "/wp-admin/login.php", "/v1/chat/completions/x"} {
		serveWithMetrics(m, notFound, http.MethodGet, p)
	}

	assert.Equal(t, 1, testutil.CollectAndCount(m.HttpRequestsTotal))
	assert.Equal(t, 4.0, testutil.ToFloat64(m.HttpRequestsTotal.WithLabelValues("other", "GET", "404")))
}

func TestMetricRecord_InFlight(t *testing.T) {
	m := newMetrics()
	var during float64

	serveWithMetrics(m, func(http.ResponseWriter, *http.Request) {
		during = testutil.ToFloat64(m.HttpRequestsInFlight)
	}, http.MethodGet, "/healthz")

	assert.Equal(t, 1.0, during)
	assert.Equal(t, 0.0, testutil.ToFloat64(m.HttpRequestsInFlight))
}

func TestMetricRecord_InFlightDecrementsOnPanic(t *testing.T) {
	m := newMetrics()

	assert.Panics(t, func() {
		serveWithMetrics(m, func(http.ResponseWriter, *http.Request) { panic("boom") }, http.MethodGet, "/healthz")
	})

	assert.Equal(t, 0.0, testutil.ToFloat64(m.HttpRequestsInFlight))
}
