package recorder

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"

	"github.com/HIMMIREDA/llmgw/internal/metric"
	"github.com/HIMMIREDA/llmgw/internal/usage"
)

type stubRecorder struct {
	accept bool
	events []usage.Event
}

func (s *stubRecorder) Record(ev usage.Event) bool {
	s.events = append(s.events, ev)
	return s.accept
}

var testEvent = usage.Event{
	Provider:         "openai",
	Model:            "gpt",
	PromptTokens:     100,
	CompletionTokens: 40,
	CostUSD:          0.25,
}

func TestInstrumentedRecorder_CountsTokensAndCost(t *testing.T) {
	m := metric.New(prometheus.NewRegistry())
	next := &stubRecorder{accept: true}
	r := NewInstrumentedRecorder(next, m)

	assert.True(t, r.Record(testEvent))
	assert.True(t, r.Record(testEvent))

	assert.Equal(t, []usage.Event{testEvent, testEvent}, next.events)
	assert.Equal(t, 200.0, testutil.ToFloat64(m.TokensTotal.WithLabelValues("openai", "gpt", "prompt")))
	assert.Equal(t, 80.0, testutil.ToFloat64(m.TokensTotal.WithLabelValues("openai", "gpt", "completion")))
	assert.InDelta(t, 0.5, testutil.ToFloat64(m.CostUsdTotal.WithLabelValues("openai", "gpt")), 1e-9)
	assert.Equal(t, 0.0, testutil.ToFloat64(m.UsageEventsDroppedTotal))
}

func TestInstrumentedRecorder_CountsDrops(t *testing.T) {
	m := metric.New(prometheus.NewRegistry())
	r := NewInstrumentedRecorder(&stubRecorder{accept: false}, m)

	assert.False(t, r.Record(testEvent))

	assert.Equal(t, 1.0, testutil.ToFloat64(m.UsageEventsDroppedTotal))
	assert.Equal(t, 100.0, testutil.ToFloat64(m.TokensTotal.WithLabelValues("openai", "gpt", "prompt")))
}

func TestInstrumentedRecorder_NilAsyncRecorderIsNotADrop(t *testing.T) {
	m := metric.New(prometheus.NewRegistry())
	var async *AsyncRecorder
	r := NewInstrumentedRecorder(async, m)

	assert.NotPanics(t, func() { assert.True(t, r.Record(testEvent)) })

	assert.Equal(t, 0.0, testutil.ToFloat64(m.UsageEventsDroppedTotal))
	assert.InDelta(t, 0.25, testutil.ToFloat64(m.CostUsdTotal.WithLabelValues("openai", "gpt")), 1e-9)
}

func TestInstrumentedRecorder_FullBufferIsADrop(t *testing.T) {
	m := metric.New(prometheus.NewRegistry())
	store := &memStore{release: make(chan struct{})}
	async := NewAsyncRecorder(store, testLogger(&syncBuffer{}), 1, 1)
	r := NewInstrumentedRecorder(async, m)

	for range 5 {
		r.Record(testEvent)
	}
	close(store.release)
	async.Close()

	assert.GreaterOrEqual(t, testutil.ToFloat64(m.UsageEventsDroppedTotal), 3.0)
	assert.Equal(t, 5.0-testutil.ToFloat64(m.UsageEventsDroppedTotal), float64(len(store.recorded())))
}

func TestNop(t *testing.T) {
	assert.True(t, Nop{}.Record(testEvent))
}
