package middleware

import (
	"net/http"
	"strconv"

	"github.com/HIMMIREDA/llmgw/internal/httpx"
	"github.com/HIMMIREDA/llmgw/internal/metrics"
	"github.com/prometheus/client_golang/prometheus"
)

func MetricRecord(metrics *metrics.Metrics) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sr := &httpx.StatusRecorder{
				W: w,
			}
			next.ServeHTTP(sr, r)
			if sr.StatusCode == 0 {
				sr.StatusCode = http.StatusOK
			}
			metrics.HttpRequestsTotal.With(prometheus.Labels{
				"method": r.Method,
				"status": strconv.Itoa(sr.StatusCode),
				"route":  r.URL.Path,
			}).Inc()
		})
	}
}
