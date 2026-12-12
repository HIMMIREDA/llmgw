package server

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/provider"
)

// *Server must implement http.Handler (ServeHTTP).
var _ http.Handler = (*Server)(nil)

type Server struct {
	logger         *slog.Logger
	server         *http.Server
	mux            *http.ServeMux
	modelProviders map[string][]provider.Provider
}

type Route struct {
	path    string
	method  string
	handler http.HandlerFunc
}

type OptionFunc func(*Server)

func New(options ...OptionFunc) *Server {
	s := &Server{
		logger: slog.Default(),
		server: &http.Server{
			Handler:           nil,
			ReadHeaderTimeout: 5 * time.Second,
		},
		mux: nil,
	}
	s.configureRouter()
	for _, o := range options {
		o(s)
	}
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
		{path: "/healthz", method: http.MethodGet, handler: s.handleGetHealth},
		{path: "/v1/chat/completions", method: http.MethodPost, handler: s.handleChat},
	}
}

func (s *Server) configureRouter() {
	mux := http.NewServeMux()
	for _, route := range s.routes() {
		pattern := fmt.Sprintf("%s %s", route.method, route.path)
		mux.HandleFunc(pattern, route.handler)
	}
	s.mux = mux
	s.server.Handler = mux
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
