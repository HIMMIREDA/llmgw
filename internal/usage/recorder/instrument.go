package recorder

import (
	"github.com/HIMMIREDA/llmgw/internal/metric"
	"github.com/HIMMIREDA/llmgw/internal/usage"
)

type InstrumentedRecorder struct {
	next    Recorder
	metrics *metric.Metrics
}

func NewInstrumentedRecorder(
	recorder Recorder,
	metrics *metric.Metrics,
) *InstrumentedRecorder {
	return &InstrumentedRecorder{
		next:    recorder,
		metrics: metrics,
	}
}

func (r *InstrumentedRecorder) Record(ev usage.Event) bool {
	r.metrics.TokensTotal.WithLabelValues(ev.Provider, ev.Model, "prompt").Add(float64(ev.PromptTokens))
	r.metrics.TokensTotal.WithLabelValues(ev.Provider, ev.Model, "completion").Add(float64(ev.CompletionTokens))
	r.metrics.CostUsdTotal.WithLabelValues(ev.Provider, ev.Model).Add(ev.CostUSD)
	ok := r.next.Record(ev)
	if !ok {
		r.metrics.UsageEventsDroppedTotal.Inc()
	}
	return ok
}
