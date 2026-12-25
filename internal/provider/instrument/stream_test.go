package instrument

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/metric"
)

type stubStream struct {
	chunks []api.ChatChunk
	err    error
	closed bool
}

func (s *stubStream) Next() (api.ChatChunk, error) {
	if len(s.chunks) == 0 {
		return api.ChatChunk{}, s.err
	}
	chunk := s.chunks[0]
	s.chunks = s.chunks[1:]
	return chunk, nil
}

func (s *stubStream) Close() error {
	s.closed = true
	return nil
}

func textChunk(text string) api.ChatChunk {
	return api.ChatChunk{Choices: []api.ChunkChoice{{Delta: api.Delta{Content: &text}}}}
}

func TestInstrumentedProvider_ChatStream(t *testing.T) {
	tests := []struct {
		name           string
		chunks         []api.ChatChunk
		err            error
		reads          int
		wantOutcome    string
		wantFirstToken int
	}{
		{"success", []api.ChatChunk{textChunk(""), textChunk("a"), textChunk("b")}, io.EOF, 4, "success", 1},
		{"breaks in the middle", []api.ChatChunk{textChunk("a")}, errors.New("cut"), 2, "error", 1},
		{"breaks before any text", []api.ChatChunk{textChunk("")}, errors.New("cut"), 2, "error", 0},
		{"closed early", []api.ChatChunk{textChunk("a"), textChunk("b")}, io.EOF, 1, "canceled", 1},
		{"client left", []api.ChatChunk{textChunk("a")}, context.Canceled, 2, "canceled", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := metric.New(prometheus.NewRegistry())
			stub := &stubStream{chunks: tt.chunks, err: tt.err}
			p := NewInstrumentedProvider(stubProvider{stream: stub}, m)

			stream, err := p.ChatStream(context.Background(), api.ChatRequest{Model: "gpt"})
			require.NoError(t, err)
			assert.Zero(t, testutil.CollectAndCount(m.ProviderRequestsTotal), "nothing is recorded before the end")

			for range tt.reads {
				_, _ = stream.Next()
			}
			require.NoError(t, stream.Close())

			assert.True(t, stub.closed)
			assert.Equal(t, 1.0, testutil.ToFloat64(m.ProviderRequestsTotal.WithLabelValues("openai", "gpt", tt.wantOutcome)))
			assert.Equal(t, 1, testutil.CollectAndCount(m.ProviderRequestsTotal))
			assert.Equal(t, 1, testutil.CollectAndCount(m.ProviderRequestDurationSeconds))
			assert.Equal(t, tt.wantFirstToken, testutil.CollectAndCount(m.ProviderTimeToFirstToken))
		})
	}
}

func TestInstrumentedProvider_ChatStreamDoesNotOpen(t *testing.T) {
	m := metric.New(prometheus.NewRegistry())
	p := NewInstrumentedProvider(stubProvider{streamErr: errors.New("connection refused")}, m)

	stream, err := p.ChatStream(context.Background(), api.ChatRequest{Model: "gpt"})

	require.Error(t, err)
	assert.Nil(t, stream)
	assert.Equal(t, 1.0, testutil.ToFloat64(m.ProviderRequestsTotal.WithLabelValues("openai", "gpt", "error")))
}
