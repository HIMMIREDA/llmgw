package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/cache"
	"github.com/HIMMIREDA/llmgw/internal/httpx"
	"github.com/HIMMIREDA/llmgw/internal/middleware"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/usage"
)

const (
	maxRequestBytes = 10 << 20 // 10 MiB
)

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxRequestBytes)
	w.Header().Set("Content-Type", "application/json")
	var chatRequest api.ChatRequest
	if err := json.NewDecoder(r.Body).Decode(&chatRequest); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			httpx.WriteError(w, http.StatusRequestEntityTooLarge, api.ErrTypeInvalidRequest, "request body is too large", "")
			return
		}
		httpx.WriteError(w, http.StatusBadRequest, api.ErrTypeInvalidRequest, "invalid JSON body: "+err.Error(), "")
		return
	}
	if chatRequest.Model == "" {
		httpx.WriteError(w, http.StatusBadRequest, api.ErrTypeInvalidRequest, "model is required", "")
		return
	}
	providers, ok := s.modelProviders[chatRequest.Model]
	if !ok || len(providers) == 0 {
		httpx.WriteError(w, http.StatusNotFound, api.ErrTypeInvalidRequest, "model "+chatRequest.Model+" is not configured", "")
		return
	}
	if chatRequest.Stream {
		s.handleChatStream(w, r, chatRequest, providers)
		return
	}
	if slices.ContainsFunc(chatRequest.Messages, func(m api.Message) bool {
		return m.Role == api.RoleFunction //nolint:staticcheck // rejecting the deprecated role on purpose
	}) {
		httpx.WriteError(w, http.StatusBadRequest, api.ErrTypeInvalidRequest, "legacy function calling is not supported, use tools", "")
		return
	}

	clientName := middleware.ClientName(r.Context())
	requestID := middleware.RequestID(r.Context())
	log := s.logger.With("request_id", requestID)
	useCache := s.cache != nil && r.Header.Get("Cache-Control") != "no-cache"
	var cacheKey string
	if useCache {
		var err error
		cacheKey, err = cache.Key(clientName, chatRequest)
		if err != nil {
			useCache = false
			log.Warn("failed while building cache key", "client", clientName, "err", err)
		} else {
			getCtx, cancel := context.WithTimeout(r.Context(), 100*time.Millisecond)
			body, found, err := s.cache.Get(getCtx, cacheKey)
			cancel()
			if found {
				var cached api.ChatResponse
				_ = json.Unmarshal(body, &cached)
				s.usageRecorder.Record(usage.Event{
					RequestID:        requestID,
					Client:           clientName,
					Model:            chatRequest.Model,
					Provider:         usage.ProviderCache,
					PromptTokens:     cached.Usage.PromptTokens,
					CompletionTokens: cached.Usage.CompletionTokens,
					CostUSD:          0,
					Cached:           true,
					CreatedAt:        time.Time{},
				})
				w.Header().Set(httpx.CacheHeader, "HIT")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(body)
				return
			}

			if err != nil {
				log.Warn("error while getting cache", "client", clientName, "cacheKey", cacheKey, "err", err)
			}
			w.Header().Set(httpx.CacheHeader, "MISS")
		}
	}

	var lastErr error
	for i, p := range providers {
		if i > 0 {
			s.metrics.FallbacksTotal.WithLabelValues(chatRequest.Model).Inc()
		}
		w.Header().Set(httpx.ProviderHeader, p.Name())
		w.Header().Set(httpx.ProviderAttemptsHeader, strconv.Itoa(i+1))
		resp, err := p.Chat(r.Context(), chatRequest)
		if err == nil {
			if useCache {
				if b, err := json.Marshal(resp); err == nil {
					setCtx, cancel := context.WithTimeout(r.Context(), 100*time.Millisecond)
					if err = s.cache.Set(setCtx, cacheKey, b, s.cacheTTL); err != nil {
						log.Warn("error while setting cache", "client", clientName, "cacheKey", cacheKey, "err", err)
					}
					cancel()
				}
			}
			price, _ := s.prices.Lookup(p.Name(), chatRequest.Model)

			s.usageRecorder.Record(usage.Event{
				RequestID:        requestID,
				Client:           clientName,
				Model:            chatRequest.Model,
				Provider:         p.Name(),
				PromptTokens:     resp.Usage.PromptTokens,
				CompletionTokens: resp.Usage.CompletionTokens,
				CostUSD:          usage.Cost(price, resp.Usage),
				Cached:           false,
				CreatedAt:        time.Time{},
			})
			httpx.WriteJSON(w, http.StatusOK, resp)
			return
		}
		lastErr = err
		log.Warn("provider failed", "provider", p.Name(), "attempt", i+1, "err", err)
		if !provider.IsRetryable(err) || r.Context().Err() != nil {
			break
		}
	}
	httpx.WriteError(w, upstreamStatus(lastErr), api.ErrTypeUpstream, lastErr.Error(), "")
}

// upstreamStatus picks the status the gateway returns when a provider fails.
//   - 4xx from the provider: the client's request is the problem, pass it through.
//   - 401/402/403 from the provider: our key or credits, a gateway problem -> 502.
//   - anything else (5xx, timeout, network error) -> 502.
func upstreamStatus(err error) int {
	var perr *provider.Error
	if !errors.As(err, &perr) {
		return http.StatusBadGateway
	}
	switch {
	case perr.StatusCode == http.StatusUnauthorized || perr.StatusCode == http.StatusPaymentRequired || perr.StatusCode == http.StatusForbidden:
		return http.StatusBadGateway
	case perr.StatusCode >= 400 && perr.StatusCode < 500:
		return perr.StatusCode
	default:
		return http.StatusBadGateway
	}
}

func (s *Server) handleChatStream(w http.ResponseWriter, r *http.Request, chatRequest api.ChatRequest, providers []provider.Provider) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	p := providers[0]

	stream, err := p.ChatStream(r.Context(), chatRequest)

	if stream != nil {
		defer stream.Close()
	}
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, api.ErrTypeServer, "internal server error occurred while opening stream", "")
		return
	}

	rc := http.NewResponseController(w)
	for {
		time.Sleep(20 * time.Second)
		resp, err := stream.Next()
		if errors.Is(err, io.EOF) {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte(fmt.Sprint("data: [DONE]\n")))
			break
		}
		body, err := json.Marshal(resp)
		status := http.StatusOK
		if err != nil {
			status = http.StatusInternalServerError
			body = []byte(`{"error":{"message":"failed to encode response","type":"` + api.ErrTypeServer + `"}}`)
			w.WriteHeader(status)
			w.Write(body)
			return
		}
		w.WriteHeader(status)
		w.Write([]byte(fmt.Sprintf("data: %s\n", string(body))))
		err = rc.Flush()
		if err != nil {
			status = http.StatusInternalServerError
			body = []byte(`{"error":{"message":"failed to encode response","type":"` + api.ErrTypeServer + `"}}`)
			w.WriteHeader(status)
			w.Write(body)
			return
		}
	}
}
