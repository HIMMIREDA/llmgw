package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/provider/mock"
	"github.com/HIMMIREDA/llmgw/internal/usage"
)

const streamBody = `{"model":"m","stream":true,"messages":[{"role":"user","content":"hi"}]}`

func textChunk(text string) api.ChatChunk {
	return api.ChatChunk{ID: "c1", Object: api.ObjectChatChunk, Model: "m", Choices: []api.ChunkChoice{{Delta: api.Delta{Content: &text}}}}
}

func usageChunk() api.ChatChunk {
	return api.ChatChunk{ID: "c1", Object: api.ObjectChatChunk, Model: "m", Choices: []api.ChunkChoice{}, Usage: &api.Usage{PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500}}
}

func events(t *testing.T, body string) []string {
	t.Helper()
	require.True(t, strings.HasSuffix(body, "\n\n"), "every event ends with an empty line")
	var out []string
	for e := range strings.SplitSeq(strings.TrimSuffix(body, "\n\n"), "\n\n") {
		data, ok := strings.CutPrefix(e, "data: ")
		require.True(t, ok, e)
		out = append(out, data)
	}
	return out
}

func text(t *testing.T, events []string) string {
	t.Helper()
	var out strings.Builder
	for _, e := range events {
		var chunk api.ChatChunk
		require.NoError(t, json.Unmarshal([]byte(e), &chunk))
		for _, c := range chunk.Choices {
			if c.Delta.Content != nil {
				out.WriteString(*c.Delta.Content)
			}
		}
	}
	return out.String()
}

func TestChatStream_HappyPathWithMock(t *testing.T) {
	srv := newTestServer(map[string][]provider.Provider{"m": {mock.New("mock")}})

	rec := postChat(t, srv, streamBody)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "text/event-stream", rec.Header().Get("Content-Type"))
	assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))
	assert.Equal(t, "mock", rec.Header().Get("X-LLMGW-Provider"))
	got := events(t, rec.Body.String())
	assert.Equal(t, "[DONE]", got[len(got)-1])
	assert.Equal(t, "mock reply to: hi\n", text(t, got[:len(got)-1]))
}

type channelStream struct {
	ctx    context.Context
	chunks chan api.ChatChunk
	closed chan struct{}
}

func (s channelStream) Next() (api.ChatChunk, error) {
	select {
	case chunk, ok := <-s.chunks:
		if !ok {
			return api.ChatChunk{}, io.EOF
		}
		return chunk, nil
	case <-s.ctx.Done():
		return api.ChatChunk{}, s.ctx.Err()
	}
}

func (s channelStream) Close() error {
	close(s.closed)
	return nil
}

type channelProvider struct {
	stubProvider
	chunks chan api.ChatChunk
	closed chan struct{}
}

func (p channelProvider) ChatStream(ctx context.Context, _ api.ChatRequest) (provider.Stream, error) {
	return channelStream{ctx: ctx, chunks: p.chunks, closed: p.closed}, nil
}

func startStream(t *testing.T, opts ...OptionFunc) (channelProvider, *bufio.Reader, context.CancelFunc) {
	t.Helper()
	p := channelProvider{chunks: make(chan api.ChatChunk, 1), closed: make(chan struct{})}
	ts := httptest.NewServer(New(append([]OptionFunc{
		WithModelProviders(map[string][]provider.Provider{"m": {p}}),
		WithClientKeys(map[string]string{hashKey(testKey): "test-client"}),
	}, opts...)...))
	t.Cleanup(ts.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/v1/chat/completions", strings.NewReader(streamBody))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+testKey)
	p.chunks <- textChunk("one")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })
	return p, bufio.NewReader(resp.Body), cancel
}

func TestChatStream_ChunksArriveOneByOne(t *testing.T) {
	p, lines, _ := startStream(t)
	next := func() string {
		line, err := lines.ReadString('\n')
		require.NoError(t, err)
		_, err = lines.ReadString('\n')
		require.NoError(t, err)
		return line
	}

	assert.Contains(t, next(), `"one"`)
	p.chunks <- textChunk("two")
	assert.Contains(t, next(), `"two"`)
	close(p.chunks)
	assert.Equal(t, "data: [DONE]\n", next())
}

type channelRecorder chan usage.Event

func (r channelRecorder) Record(e usage.Event) bool {
	r <- e
	return true
}

func TestChatStream_ClientLeaves(t *testing.T) {
	recorded := make(channelRecorder, 1)
	p, _, cancel := startStream(t, WithUsageRecorder(recorded))

	cancel()

	select {
	case <-p.closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the provider stream is still open")
	}
	select {
	case e := <-recorded:
		assert.Equal(t, "test-client", e.Client)
		assert.Equal(t, 1, e.PromptTokens)
		assert.Equal(t, 1, e.CompletionTokens)
	case <-time.After(5 * time.Second):
		t.Fatal("a client that leaves must still be counted")
	}
}

func TestChatStream_FallbackBeforeTheFirstChunk(t *testing.T) {
	good := stubProvider{name: "second", chunks: []api.ChatChunk{textChunk("hi")}}
	tests := []struct {
		name         string
		first        stubProvider
		wantStatus   int
		wantProvider string
		wantAttempts string
	}{
		{"does not open", stubProvider{err: perr(503)}, 200, "second", "2"},
		{"breaks before the first chunk", stubProvider{streamErr: errors.New("cut")}, 200, "second", "2"},
		{"empty stream", stubProvider{}, 200, "second", "2"},
		{"400 stops", stubProvider{err: perr(400)}, 400, "first", "1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.first.name = "first"
			srv := newTestServer(map[string][]provider.Provider{"m": {tt.first, good}})

			rec := postChat(t, srv, streamBody)

			assert.Equal(t, tt.wantStatus, rec.Code, rec.Body.String())
			assert.Equal(t, tt.wantProvider, rec.Header().Get("X-LLMGW-Provider"))
			assert.Equal(t, tt.wantAttempts, rec.Header().Get("X-LLMGW-Attempts"))
			if tt.wantStatus == http.StatusOK {
				assert.Equal(t, "[DONE]", events(t, rec.Body.String())[1])
			}
		})
	}
}

func TestChatStream_AllProvidersFail(t *testing.T) {
	srv := newTestServer(map[string][]provider.Provider{"m": {stubProvider{err: perr(503)}, stubProvider{streamErr: errors.New("cut")}}})

	rec := postChat(t, srv, streamBody)

	assert.Equal(t, http.StatusBadGateway, rec.Code)
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	var body api.ErrorResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, api.ErrTypeUpstream, body.Error.Type)
}

func TestChatStream_ErrorInTheMiddle(t *testing.T) {
	secondCalls := 0
	srv := newTestServer(map[string][]provider.Provider{"m": {
		stubProvider{chunks: []api.ChatChunk{textChunk("half")}, streamErr: errors.New("cut")},
		stubProvider{calls: &secondCalls},
	}})

	rec := postChat(t, srv, streamBody)

	assert.Equal(t, http.StatusOK, rec.Code)
	got := events(t, rec.Body.String())
	require.Len(t, got, 2)
	assert.Equal(t, "half", text(t, got[:1]))
	assert.JSONEq(t, `{"error":{"message":"cut","type":"upstream_error"}}`, got[1])
	assert.Zero(t, secondCalls)
}

func TestChatStream_Usage(t *testing.T) {
	lastChunkWithUsage := textChunk("hi")
	lastChunkWithUsage.Usage = usageChunk().Usage
	tests := []struct {
		name       string
		body       string
		chunks     []api.ChatChunk
		streamErr  error
		wantEvents int
		wantUsage  bool
		wantPrompt int
		wantOutput int
		wantCost   float64
	}{
		{"hidden by default", streamBody, []api.ChatChunk{textChunk("hi"), usageChunk()}, nil, 2, false, 1000, 500, 0.002},
		{"shown when asked", strings.Replace(streamBody, `"stream":true`, `"stream":true,"stream_options":{"include_usage":true}`, 1), []api.ChatChunk{textChunk("hi"), usageChunk()}, nil, 3, true, 1000, 500, 0.002},
		{"removed from a chunk with text", streamBody, []api.ChatChunk{lastChunkWithUsage}, nil, 2, false, 1000, 500, 0.002},
		{"estimated when missing", streamBody, []api.ChatChunk{textChunk("12345678")}, nil, 2, false, 1, 2, 0.000005},
		{"estimated when the stream breaks", streamBody, []api.ChatChunk{textChunk("1234")}, errors.New("cut"), 2, false, 1, 1, 0.000003},
		{"known before the stream breaks", streamBody, []api.ChatChunk{textChunk("hi"), usageChunk()}, errors.New("cut"), 2, false, 1000, 500, 0.002},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeUsageStore{}
			srv, rec := newUsageServer(t, store, []provider.Provider{stubProvider{name: "first", chunks: tt.chunks, streamErr: tt.streamErr}})

			resp := postChat(t, srv, tt.body)
			rec.Close()

			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			assert.Len(t, events(t, resp.Body.String()), tt.wantEvents)
			assert.Equal(t, tt.wantUsage, strings.Contains(resp.Body.String(), `"usage"`))
			recorded := store.recorded()
			require.Len(t, recorded, 1)
			assert.Equal(t, "test-client", recorded[0].Client)
			assert.Equal(t, "first", recorded[0].Provider)
			assert.Equal(t, tt.wantPrompt, recorded[0].PromptTokens)
			assert.Equal(t, tt.wantOutput, recorded[0].CompletionTokens)
			assert.InDelta(t, tt.wantCost, recorded[0].CostUSD, 1e-12)
		})
	}
}

func TestChatStream_SkipsTheCache(t *testing.T) {
	calls := 0
	c := newFakeCache()
	srv := newCachedServer(stubProvider{calls: &calls, chunks: []api.ChatChunk{textChunk("hi")}}, c)

	for range 2 {
		rec := postChat(t, srv, streamBody)
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Empty(t, rec.Header().Get("X-LLMGW-Cache"))
	}
	assert.Equal(t, 2, calls)
}
