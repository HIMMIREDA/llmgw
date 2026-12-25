package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/httpx"
	"github.com/HIMMIREDA/llmgw/internal/middleware"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/usage"
)

func (s *Server) handleChatStream(w http.ResponseWriter, r *http.Request, req api.ChatRequest, providers []provider.Provider) {
	log := s.logger.With("request_id", middleware.RequestID(r.Context()))

	stream, chunk, p, err := s.openStream(w, r, req, providers, log)
	if err != nil {
		httpx.WriteError(w, upstreamStatus(err), api.ErrTypeUpstream, err.Error(), "")
		return
	}
	defer func() { _ = stream.Close() }()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)

	var tokens *api.Usage
	var estimator usage.Estimator
	clientLeft := false
	for err == nil {
		if chunk.Usage != nil {
			tokens = chunk.Usage
		}
		estimator.Add(chunk)
		if forClient(&chunk, req) {
			if err = writeEvent(w, chunk); err != nil {
				clientLeft = true
				break
			}
		}
		chunk, err = stream.Next()
	}

	switch {
	case errors.Is(err, io.EOF):
		_ = writeData(w, []byte("[DONE]"))
	case clientLeft || r.Context().Err() != nil:
		log.Info("client left before the end of the stream", "provider", p.Name())
	default:
		// The client already has a 200 and half of the answer: too late to fall back.
		log.Warn("stream interrupted", "provider", p.Name(), "err", err)
		_ = writeEvent(w, api.ErrorResponse{Error: api.ErrorDetail{Message: err.Error(), Type: api.ErrTypeUpstream}})
	}

	if tokens == nil {
		// if client quits before the gateway gets the usage from provider, we have to estimate input + output tokens
		// otherwise a client could skip the bill by leaving just before the end.
		tokens = new(estimator.Usage(req))
		log.Warn("stream ended without usage, recording an estimate", "provider", p.Name(),
			"prompt_tokens", tokens.PromptTokens, "completion_tokens", tokens.CompletionTokens)
	}
	s.recordUsage(r.Context(), p.Name(), req.Model, *tokens)
}

// openStream returns the first stream that gives a chunk, and that chunk.
// Nothing is sent to the client before, so we can still try another provider.
func (s *Server) openStream(w http.ResponseWriter, r *http.Request, req api.ChatRequest, providers []provider.Provider, log *slog.Logger) (provider.Stream, api.ChatChunk, provider.Provider, error) {
	var lastErr error
	for i, p := range providers {
		if i > 0 {
			s.metrics.FallbacksTotal.WithLabelValues(req.Model).Inc()
		}
		w.Header().Set(httpx.ProviderHeader, p.Name())
		w.Header().Set(httpx.ProviderAttemptsHeader, strconv.Itoa(i+1))

		stream, err := p.ChatStream(r.Context(), req)
		if err == nil {
			var first api.ChatChunk
			if first, err = stream.Next(); err == nil {
				return stream, first, p, nil
			}
			_ = stream.Close()
			if errors.Is(err, io.EOF) {
				err = errors.New("provider returned an empty stream")
			}
		}

		lastErr = err
		log.Warn("provider failed", "provider", p.Name(), "attempt", i+1, "err", err)
		if !provider.IsRetryable(err) || r.Context().Err() != nil {
			break
		}
	}
	return nil, api.ChatChunk{}, nil, lastErr
}

// forClient hides the usage that we always ask providers for, unless the client
// asked for it too. It returns false when nothing is left to send.
func forClient(chunk *api.ChatChunk, req api.ChatRequest) bool {
	if chunk.Usage == nil || (req.StreamOptions != nil && req.StreamOptions.IncludeUsage) {
		return true
	}
	chunk.Usage = nil
	return len(chunk.Choices) > 0
}

func writeEvent(w http.ResponseWriter, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeData(w, data)
}

func writeData(w http.ResponseWriter, data []byte) error {
	if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
		return err
	}
	return http.NewResponseController(w).Flush()
}
