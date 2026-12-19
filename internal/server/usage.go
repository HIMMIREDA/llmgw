package server

import (
	"context"
	"net/http"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/httpx"
	"github.com/HIMMIREDA/llmgw/internal/middleware"
)

const (
	defaultUsageWindow = 30 * 24 * time.Hour
	usageQueryTimeout  = 5 * time.Second
)

func (s *Server) handleGetUsage(w http.ResponseWriter, r *http.Request) {
	if s.usageStore == nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, api.ErrTypeServer, "usage tracking is not enabled", "usage_disabled")
		return
	}

	to := s.now().UTC()
	from := to.Add(-defaultUsageWindow)
	var ok bool
	if to, ok = parseTimeParam(w, r, "to", to); !ok {
		return
	}
	if from, ok = parseTimeParam(w, r, "from", from); !ok {
		return
	}
	if !from.Before(to) {
		httpx.WriteError(w, http.StatusBadRequest, api.ErrTypeInvalidRequest, "from must be before to", "")
		return
	}

	client := middleware.ClientName(r.Context())
	ctx, cancel := context.WithTimeout(r.Context(), usageQueryTimeout)
	defer cancel()
	rows, err := s.usageStore.Summary(ctx, client, from, to)
	if err != nil {
		s.logger.Error("usage summary failed", "err", err, "client", client, "request_id", middleware.RequestID(r.Context()))
		httpx.WriteError(w, http.StatusInternalServerError, api.ErrTypeServer, "could not load usage", "")
		return
	}

	resp := api.UsageResponse{Client: client, From: from, To: to, Models: make([]api.ModelUsage, 0, len(rows))}
	for _, u := range rows {
		resp.TotalCostUSD += u.CostUSD
		resp.Models = append(resp.Models, api.ModelUsage{
			Model:            u.Model,
			Provider:         u.Provider,
			Requests:         u.Requests,
			CachedRequests:   u.CachedRequests,
			PromptTokens:     u.PromptTokens,
			CompletionTokens: u.CompletionTokens,
			CostUSD:          u.CostUSD,
		})
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

func parseTimeParam(w http.ResponseWriter, r *http.Request, name string, def time.Time) (time.Time, bool) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, true
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		httpx.WriteError(w, http.StatusBadRequest, api.ErrTypeInvalidRequest, name+" must be an RFC3339 time, e.g. 2026-12-01T00:00:00Z", "")
		return time.Time{}, false
	}
	return t.UTC(), true
}
