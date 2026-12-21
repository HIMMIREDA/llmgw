package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/cache"
	"github.com/HIMMIREDA/llmgw/internal/metric"
	"github.com/HIMMIREDA/llmgw/internal/middleware"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/ratelimit"
	"github.com/HIMMIREDA/llmgw/internal/usage"
	"github.com/HIMMIREDA/llmgw/internal/usage/recorder"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// *Server must implement http.Handler (ServeHTTP).
var _ http.Handler = (*Server)(nil)

type Server struct {
	logger         *slog.Logger
	server         *http.Server
	modelProviders map[string][]provider.Provider
	clientKeys     map[string]string
	cache          cache.Cache
	cacheTTL       time.Duration
	rateLimiter    ratelimit.RateLimiter
	usageStore     usage.Store
	usageRecorder  recorder.Recorder
	prices         usage.Prices
	metricRegistry *prometheus.Registry
	metrics        *metric.Metrics
	now            func() time.Time
}

type Route struct {
	path    string
	method  string
	handler http.HandlerFunc
	public  bool
}

type OptionFunc func(*Server)

func New(options ...OptionFunc) *Server {

	s := &Server{
		logger: slog.Default(),
		now:    time.Now,
		server: &http.Server{
			Handler:           nil,
			ReadHeaderTimeout: 5 * time.Second,
		},
	}
	for _, o := range options {
		o(s)
	}

	if s.metrics == nil || s.metricRegistry == nil {
		s.metricRegistry = prometheus.NewRegistry()
		s.metrics = metric.New(s.metricRegistry)
	}

	if s.usageRecorder == nil {
		s.usageRecorder = recorder.Nop{}
	}

	s.configureRouter()

	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	s.server.Handler.ServeHTTP(w, req)
}

func (s *Server) ListenAndServe() error {
	return s.server.ListenAndServe()
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.server.Shutdown(ctx)
}

func (s *Server) routes() []Route {
	return []Route{
		{path: "/healthz", method: http.MethodGet, handler: s.handleGetHealth, public: true},
		{path: "/v1/chat/completions", method: http.MethodPost, handler: s.handleChat, public: false},
		{path: "/v1/usage", method: http.MethodGet, handler: s.handleGetUsage, public: false},
		{path: "/metrics", method: http.MethodGet, handler: promhttp.HandlerFor(s.metricRegistry, promhttp.HandlerOpts{}).ServeHTTP, public: true},
	}
}

func (s *Server) configureRouter() {
	mux := http.NewServeMux()
	routePaths := make([]string, 0, len(s.routes()))
	for _, route := range s.routes() {
		routePaths = append(routePaths, route.path)
		pattern := fmt.Sprintf("%s %s", route.method, route.path)
		var handler http.Handler = route.handler
		if !route.public {
			handler = middleware.RateLimit(s.rateLimiter, s.logger)(handler)
			handler = middleware.Auth(s.clientKeys)(handler)
		}

		mux.Handle(pattern, handler)
	}
	var h http.Handler = mux
	h = middleware.Logging(s.logger)(h)
	h = middleware.WithRequestID()(h)
	h = middleware.MetricRecord(routePaths, s.metrics)(h)
	s.server.Handler = h
}

func WithAddr(addr string) OptionFunc {
	return func(s *Server) {
		s.server.Addr = addr
	}
}

func WithReadHeaderTimeout(readHeaderTimeout int) OptionFunc {
	return func(s *Server) {
		s.server.ReadHeaderTimeout = time.Duration(readHeaderTimeout) * time.Second
	}
}

func WithModelProviders(modelProviders map[string][]provider.Provider) OptionFunc {
	return func(s *Server) {
		s.modelProviders = modelProviders
	}
}

func WithLogger(logger *slog.Logger) OptionFunc {
	return func(s *Server) {
		s.logger = logger
	}
}

func WithClientKeys(keys map[string]string) OptionFunc {
	return func(s *Server) {
		s.clientKeys = keys
	}
}

func WithCache(c cache.Cache, ttl time.Duration) OptionFunc {
	return func(s *Server) {
		if c != nil {
			s.cache = c
			s.cacheTTL = ttl
		}
	}
}

func WithRateLimiter(rateLimiter ratelimit.RateLimiter) OptionFunc {
	return func(s *Server) {
		s.rateLimiter = rateLimiter

	}
}

func WithUsageStore(usageStore usage.Store) OptionFunc {
	return func(s *Server) {
		if usageStore != nil {
			s.usageStore = usageStore
		}
	}
}

func WithUsageRecorder(usageRecorder recorder.Recorder) OptionFunc {
	return func(s *Server) {
		if usageRecorder != nil {
			s.usageRecorder = usageRecorder
		}
	}
}

func WithPrices(p usage.Prices) OptionFunc {
	return func(s *Server) {
		s.prices = p
	}
}

func WithMetrics(reg *prometheus.Registry, m *metric.Metrics) OptionFunc {
	return func(s *Server) {
		s.metricRegistry = reg
		s.metrics = m
	}
}
