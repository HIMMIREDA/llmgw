package middleware

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/httpx"
	"github.com/HIMMIREDA/llmgw/internal/metric"
	"github.com/prometheus/client_golang/prometheus"
)

func MetricRecord(routePaths []string, metrics *metric.Metrics) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sr := &httpx.StatusRecorder{
				W: w,
			}
			start := time.Now()
			method := r.Method
			route := r.URL.Path

			if !slices.Contains(routePaths, route) {
				route = "other"
			}

			metrics.HttpRequestsInFlight.Inc()
			defer metrics.HttpRequestsInFlight.Dec()

			next.ServeHTTP(sr, r)
			if sr.StatusCode == 0 {
				sr.StatusCode = http.StatusOK
			}

			metrics.HttpRequestDurationSeconds.With(
				prometheus.Labels{
					"method": method,
					"route":  route,
				},
			).Observe(time.Since(start).Seconds())
			metrics.HttpRequestsTotal.With(prometheus.Labels{
				"method": method,
				"status": strconv.Itoa(sr.StatusCode),
				"route":  route,
			}).Inc()
		})
	}
}
