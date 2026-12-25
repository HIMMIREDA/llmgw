package instrument

import (
	"context"
	"errors"
	"io"
	"slices"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

// instrumentedStream records the call when the stream ends, because most of the
// work happens after ChatStream returns.
type instrumentedStream struct {
	next       provider.Stream
	provider   *InstrumentedProvider
	model      string
	start      time.Time
	firstToken bool
	recorded   bool
}

func (p *InstrumentedProvider) ChatStream(ctx context.Context, req api.ChatRequest) (provider.Stream, error) {
	start := time.Now()
	stream, err := p.next.ChatStream(ctx, req)
	if err != nil {
		p.record(req.Model, start, err)
		return nil, err
	}
	return &instrumentedStream{next: stream, provider: p, model: req.Model, start: start}, nil
}

func (s *instrumentedStream) Next() (api.ChatChunk, error) {
	chunk, err := s.next.Next()
	switch {
	case errors.Is(err, io.EOF):
		s.record(nil)
	case err != nil:
		s.record(err)
	case !s.firstToken && hasToken(chunk):
		s.firstToken = true
		s.provider.metrics.ProviderTimeToFirstToken.
			WithLabelValues(s.provider.Name(), s.model).
			Observe(time.Since(s.start).Seconds())
	}
	return chunk, err
}

// Close before the end means that nobody wants the rest of the answer.
func (s *instrumentedStream) Close() error {
	s.record(context.Canceled)
	return s.next.Close()
}

func (s *instrumentedStream) record(err error) {
	if s.recorded {
		return
	}
	s.recorded = true
	s.provider.record(s.model, s.start, err)
}

func hasToken(chunk api.ChatChunk) bool {
	return slices.ContainsFunc(chunk.Choices, func(c api.ChunkChoice) bool {
		return len(c.Delta.ToolCalls) > 0 || (c.Delta.Content != nil && *c.Delta.Content != "")
	})
}
