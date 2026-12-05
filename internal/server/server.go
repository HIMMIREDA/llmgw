package server

import (
	"context"
	"net/http"
	"time"
)

type Server struct {
	server *http.Server
	mux    *http.ServeMux
}

// *Server must implement http.Handler (ServeHTTP).
var _ http.Handler = (*Server)(nil)

type OptionFunc func(*Server)

func New(options ...OptionFunc) *Server {
	router := NewRouter()
	s := &Server{
		server: &http.Server{
			Handler:           router,
			ReadHeaderTimeout: 5 * time.Second,
		},
		mux: router,
	}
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
