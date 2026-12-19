package httpx

import "net/http"

type StatusRecorder struct {
	W          http.ResponseWriter
	StatusCode int
	Bytes      int
}

func (sr *StatusRecorder) Header() http.Header {
	return sr.W.Header()
}

func (sr *StatusRecorder) Write(b []byte) (int, error) {
	if sr.StatusCode == 0 {
		sr.StatusCode = http.StatusOK
	}
	n, err := sr.W.Write(b)
	sr.Bytes += n
	return n, err
}

func (sr *StatusRecorder) Unwrap() http.ResponseWriter { return sr.W }

func (sr *StatusRecorder) WriteHeader(statusCode int) {
	sr.StatusCode = statusCode
	sr.W.WriteHeader(statusCode)
}
