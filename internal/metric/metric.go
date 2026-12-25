package metric

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

type Metrics struct {
	HttpRequestsTotal              *prometheus.CounterVec
	HttpRequestDurationSeconds     *prometheus.HistogramVec
	HttpRequestsInFlight           prometheus.Gauge
	ProviderRequestsTotal          *prometheus.CounterVec
	ProviderRequestDurationSeconds *prometheus.HistogramVec
	ProviderTimeToFirstToken       *prometheus.HistogramVec
	FallbacksTotal                 *prometheus.CounterVec
	CacheRequestsTotal             *prometheus.CounterVec
	RateLimitedTotal               *prometheus.CounterVec
	TokensTotal                    *prometheus.CounterVec
	CostUsdTotal                   *prometheus.CounterVec
	UsageEventsDroppedTotal        prometheus.Counter
}

func New(reg prometheus.Registerer) *Metrics {
	return &Metrics{
		HttpRequestsTotal: promauto.With(reg).NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "llmgw",
				Name:      "http_requests_total",
				Help:      "HTTP requests handled by the gateway.",
			},
			[]string{"route", "method", "status"},
		),
		HttpRequestDurationSeconds: promauto.With(reg).NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace:                   "llmgw",
				Name:                        "http_request_duration_seconds",
				Help:                        "Time to handle an HTTP request, including provider calls.",
				NativeHistogramBucketFactor: 1.1,
			},
			[]string{"route", "method"},
		),
		HttpRequestsInFlight: promauto.With(reg).NewGauge(
			prometheus.GaugeOpts{
				Namespace: "llmgw",
				Name:      "http_requests_in_flight",
				Help:      "HTTP requests currently being handled.",
			},
		),
		ProviderRequestsTotal: promauto.With(reg).NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "llmgw",
				Name:      "provider_requests_total",
				Help:      "Calls made to upstream providers, by result.",
			},
			[]string{"provider", "model", "outcome"},
		),
		ProviderRequestDurationSeconds: promauto.With(reg).NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace:                   "llmgw",
				Name:                        "provider_request_duration_seconds",
				Help:                        "Time an upstream provider took to answer.",
				NativeHistogramBucketFactor: 1.1,
			},
			[]string{"provider", "model"},
		),
		ProviderTimeToFirstToken: promauto.With(reg).NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace:                   "llmgw",
				Name:                        "provider_time_to_first_token_seconds",
				Help:                        "Time from a streaming call to the first text or tool call received.",
				NativeHistogramBucketFactor: 1.1,
			},
			[]string{"provider", "model"},
		),
		FallbacksTotal: promauto.With(reg).NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "llmgw",
				Name:      "fallbacks_total",
				Help:      "Times a request moved on to the next provider in its route.",
			},
			[]string{"model"},
		),
		CacheRequestsTotal: promauto.With(reg).NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "llmgw",
				Name:      "cache_requests_total",
				Help:      "Response cache lookups, by result.",
			},
			[]string{"result"},
		),
		RateLimitedTotal: promauto.With(reg).NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "llmgw",
				Name:      "rate_limited_total",
				Help:      "Requests rejected with 429 by the rate limiter.",
			},
			[]string{"client"},
		),
		TokensTotal: promauto.With(reg).NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "llmgw",
				Name:      "tokens_total",
				Help:      "Tokens reported by providers.",
			},
			[]string{"provider", "model", "kind"},
		),
		CostUsdTotal: promauto.With(reg).NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "llmgw",
				Name:      "cost_usd_total",
				Help:      "Estimated spend in USD, from the configured prices.",
			},
			[]string{"provider", "model"},
		),
		UsageEventsDroppedTotal: promauto.With(reg).NewCounter(
			prometheus.CounterOpts{
				Namespace: "llmgw",
				Name:      "usage_events_dropped_total",
				Help:      "Usage events dropped because the recorder buffer was full.",
			},
		),
	}
}
