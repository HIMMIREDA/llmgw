package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

const maxRequestBytes = 10 << 20 // 10 MiB

const (
	errTypeInvalidRequest = "invalid_request_error"
	errTypeUpstream       = "upstream_error"
	errTypeServer         = "server_error"
)

type ErrorResponse struct {
	Error ErrorDetail `json:"error"`
}

type ErrorDetail struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)

	var chatRequest api.ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&chatRequest); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, errTypeInvalidRequest, "request body is too large")
			return
		}
		writeError(w, http.StatusBadRequest, errTypeInvalidRequest, "invalid JSON body: "+err.Error())
		return
	}
	if chatRequest.Model == "" {
		writeError(w, http.StatusBadRequest, errTypeInvalidRequest, "model is required")
		return
	}
	providers, ok := s.modelProviders[chatRequest.Model]
	if !ok || len(providers) == 0 {
		writeError(w, http.StatusNotFound, errTypeInvalidRequest, "model "+chatRequest.Model+" is not configured")
		return
	}
	if chatRequest.Stream {
		writeError(w, http.StatusBadRequest, errTypeInvalidRequest, "stream is not supported yet")
		return
	}
	if slices.ContainsFunc(chatRequest.Messages, func(m api.Message) bool {
		return m.Role == api.RoleFunction //nolint:staticcheck // rejecting the deprecated role on purpose
	}) {
		writeError(w, http.StatusBadRequest, errTypeInvalidRequest, "legacy function calling is not supported, use tools")
		return
	}

	// fallback loop
	var lastErr error
	for i, p := range providers {
		w.Header().Set("X-LLMGW-Provider", p.Name())
		w.Header().Set("X-LLMGW-Attempts", strconv.Itoa(i+1))
		resp, err := p.Chat(r.Context(), chatRequest)
		if err == nil {
			writeJSON(w, http.StatusOK, resp)
			return
		}
		lastErr = err
		s.logger.Warn("provider failed", "provider", p.Name(), "attempt", i+1, "err", err)
		if !provider.IsRetryable(err) || r.Context().Err() != nil {
			break
		}
	}
	writeError(w, upstreamStatus(lastErr), errTypeUpstream, lastErr.Error())
}

// upstreamStatus picks the status the gateway returns when a provider fails.
//   - 4xx from the provider: the client's request is the problem, pass it through.
//   - 401/403 from the provider: our api key is wrong, a gateway problem -> 502.
//   - anything else (5xx, timeout, network error) -> 502.
func upstreamStatus(err error) int {
	var perr *provider.Error
	if !errors.As(err, &perr) {
		return http.StatusBadGateway
	}
	switch {
	case perr.StatusCode == http.StatusUnauthorized || perr.StatusCode == http.StatusForbidden:
		return http.StatusBadGateway
	case perr.StatusCode >= 400 && perr.StatusCode < 500:
		return perr.StatusCode
	default:
		return http.StatusBadGateway
	}
}

func writeError(w http.ResponseWriter, status int, errType, message string) {
	writeJSON(w, status, ErrorResponse{Error: ErrorDetail{Message: message, Type: errType}})
}

// writeJSON encodes v before writing anything, so a marshal failure can still
// become a clean 500 instead of a half-written body.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		status = http.StatusInternalServerError
		body = []byte(`{"error":{"message":"failed to encode response","type":"` + errTypeServer + `"}}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
