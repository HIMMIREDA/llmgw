package server

import (
	"fmt"
	"net/http"
)

type RouteHandler func(args ...any) http.HandlerFunc

type Route struct {
	path    string
	method  string
	handler RouteHandler
}

var routes []Route = []Route{
	{path: "/healthz", method: http.MethodGet, handler: GetHealth},
}

func NewRouter() *http.ServeMux {
	mux := http.NewServeMux()
	for _, route := range routes {
		pattern := fmt.Sprintf("%s %s", route.method, route.path)
		mux.HandleFunc(pattern, route.handler())
	}
	return mux
}
