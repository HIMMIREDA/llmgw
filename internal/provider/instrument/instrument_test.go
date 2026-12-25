package instrument

import (
	"context"
	"errors"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/metric"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

type stubProvider struct {
	resp api.ChatResponse
	err  error

	stream    provider.Stream
	streamErr error
}

func (stubProvider) Name() string        { return "openai" }
func (stubProvider) Type() provider.Type { return "openai" }
func (s stubProvider) Chat(context.Context, api.ChatRequest) (api.ChatResponse, error) {
	return s.resp, s.err
}
func (s stubProvider) ChatStream(context.Context, api.ChatRequest) (provider.Stream, error) {
	return s.stream, s.streamErr
}

func TestInstrumentedProvider_PassesThroughIdentity(t *testing.T) {
	p := NewInstrumentedProvider(stubProvider{}, metric.New(prometheus.NewRegistry()))

	assert.Equal(t, "openai", p.Name())
	assert.Equal(t, provider.Type("openai"), p.Type())
}

func TestInstrumentedProvider_Chat(t *testing.T) {
	tests := []struct {
		name    string
		stub    stubProvider
		outcome string
	}{
		{"success", stubProvider{resp: api.ChatResponse{ID: "chatcmpl-1"}}, "success"},
		{"error", stubProvider{err: &provider.Error{Provider: "openai", StatusCode: 503}}, "error"},
		{"network error", stubProvider{err: errors.New("connection refused")}, "error"},
		{"client left", stubProvider{err: context.Canceled}, "canceled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := metric.New(prometheus.NewRegistry())
			p := NewInstrumentedProvider(tt.stub, m)

			resp, err := p.Chat(context.Background(), api.ChatRequest{Model: "gpt"})

			assert.Equal(t, tt.stub.resp, resp)
			require.Equal(t, tt.stub.err, err)
			assert.Equal(t, 1.0, testutil.ToFloat64(m.ProviderRequestsTotal.WithLabelValues("openai", "gpt", tt.outcome)))
			assert.Equal(t, 1, testutil.CollectAndCount(m.ProviderRequestsTotal))
			assert.Equal(t, 1, testutil.CollectAndCount(m.ProviderRequestDurationSeconds))
		})
	}
}
