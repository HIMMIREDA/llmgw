package instrument

import (
	"context"
	"errors"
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
	p.record(req.Model, start, err)
	return resp, err
}

func (p *InstrumentedProvider) record(model string, start time.Time, err error) {
	p.metrics.ProviderRequestDurationSeconds.With(prometheus.Labels{
		"provider": p.Name(),
		"model":    model,
	}).Observe(time.Since(start).Seconds())
	p.metrics.ProviderRequestsTotal.With(prometheus.Labels{
		"provider": p.Name(),
		"model":    model,
		"outcome":  outcome(err),
	}).Inc()
}

func outcome(err error) string {
	switch {
	case err == nil:
		return "success"
	case errors.Is(err, context.Canceled): // the client left, the provider did nothing wrong
		return "canceled"
	default:
		return "error"
	}
}
