package instrument

import (
	"context"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/metric"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/prometheus/client_golang/prometheus"
)

type InstrumentedProvider struct {
	next    provider.Provider
	metrics *metric.Metrics
}

func NewInstrumentedProvider(
	provider provider.Provider,
	metrics *metric.Metrics,
) *InstrumentedProvider {
	return &InstrumentedProvider{
		next:    provider,
		metrics: metrics,
	}
}

func (p *InstrumentedProvider) Name() string {
	return p.next.Name()
}

func (p *InstrumentedProvider) Type() provider.Type {
	return p.next.Type()
}

func (p *InstrumentedProvider) Chat(ctx context.Context, req api.ChatRequest) (api.ChatResponse, error) {
	start := time.Now()

	resp, err := p.next.Chat(ctx, req)
	outcome := "success"
	if err != nil {
		outcome = "error"
	}

	p.metrics.ProviderRequestDurationSeconds.With(prometheus.Labels{
		"provider": p.Name(),
		"model":    req.Model,
	}).Observe(time.Since(start).Seconds())
	p.metrics.ProviderRequestsTotal.With(prometheus.Labels{
		"provider": p.Name(),
		"model":    req.Model,
		"outcome":  outcome,
	}).Inc()
	return resp, err
}

func (p *InstrumentedProvider) ChatStream(ctx context.Context, req api.ChatRequest) (provider.Stream, error) {
	return p.next.ChatStream(ctx, req)
}
