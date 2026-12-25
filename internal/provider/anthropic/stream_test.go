package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

const messageStart = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","content":[],"model":"claude-test","stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":25,"output_tokens":1}}}

`

var streamRequest = api.ChatRequest{
	Model:    "claude-test",
	Messages: []api.Message{{Role: api.RoleUser, Content: api.Content{Text: "hi"}}},
}

func readStream(t *testing.T, events string) ([]string, error) {
	t.Helper()
	srv, _, gotBody := fakeAnthropic(t, http.StatusOK, events)
	stream, err := New("anthropic", srv.URL, "k", time.Second).ChatStream(context.Background(), streamRequest)
	require.NoError(t, err)
	defer stream.Close() //nolint:errcheck
	assert.Contains(t, string(*gotBody), `"stream":true`)

	var chunks []string
	for {
		chunk, err := stream.Next()
		if errors.Is(err, io.EOF) {
			return chunks, nil
		}
		if err != nil {
			return chunks, err
		}
		assert.Equal(t, "msg_1", chunk.ID)
		assert.Equal(t, api.ObjectChatChunk, chunk.Object)
		assert.Equal(t, "claude-test", chunk.Model)
		assert.NotZero(t, chunk.Created)
		b, err := json.Marshal(map[string]any{"choices": chunk.Choices, "usage": chunk.Usage})
		require.NoError(t, err)
		chunks = append(chunks, string(b))
	}
}

func assertChunks(t *testing.T, want, got []string) {
	t.Helper()
	require.Len(t, got, len(want))
	for i := range want {
		assert.JSONEq(t, want[i], got[i])
	}
}

func TestChatStream_Text(t *testing.T) {
	chunks, err := readStream(t, messageStart+`event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"hmm"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"abc"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}

event: ping
data: {"type":"ping"}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Hello"}}

event: something_new
data: {"type":"something_new","value":1}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"!"}}

event: content_block_stop
data: {"type":"content_block_stop","index":1}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn","stop_sequence":null},"usage":{"output_tokens":15}}

event: message_stop
data: {"type":"message_stop"}

`)
	require.NoError(t, err)
	assertChunks(t, []string{
		`{"choices":[{"index":0,"delta":{"role":"assistant","content":"Hello"},"finish_reason":null}],"usage":null}`,
		`{"choices":[{"index":0,"delta":{"content":"!"},"finish_reason":null}],"usage":null}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":null}`,
		`{"choices":[],"usage":{"prompt_tokens":25,"completion_tokens":15,"total_tokens":40}}`,
	}, chunks)
}

func TestChatStream_ToolCalls(t *testing.T) {
	chunks, err := readStream(t, messageStart+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Let me check"}}

data: {"type":"content_block_stop","index":0}

data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"get_weather","input":{}}}

data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":""}}

data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"city\":"}}

data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"Paris\"}"}}

data: {"type":"content_block_stop","index":1}

data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_2","name":"get_time","input":{}}}

data: {"type":"content_block_stop","index":2}

data: {"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"input_tokens":30,"output_tokens":89}}

data: {"type":"message_stop"}

`)
	require.NoError(t, err)
	assertChunks(t, []string{
		`{"choices":[{"index":0,"delta":{"role":"assistant","content":"Let me check"},"finish_reason":null}],"usage":null}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"toolu_1","type":"function","function":{"name":"get_weather","arguments":""}}]},"finish_reason":null}],"usage":null}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"city\":"}}]},"finish_reason":null}],"usage":null}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"Paris\"}"}}]},"finish_reason":null}],"usage":null}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"toolu_2","type":"function","function":{"name":"get_time","arguments":""}}]},"finish_reason":null}],"usage":null}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"function":{"arguments":"{}"}}]},"finish_reason":null}],"usage":null}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":null}`,
		`{"choices":[],"usage":{"prompt_tokens":30,"completion_tokens":89,"total_tokens":119}}`,
	}, chunks)
}

func TestChatStream_NoUsage(t *testing.T) {
	chunks, err := readStream(t, `data: {"type":"message_start","message":{"id":"msg_1","model":"claude-test","usage":{"input_tokens":null,"output_tokens":null}}}

data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}

data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":null}

data: {"type":"message_stop"}

`)
	require.NoError(t, err)
	assertChunks(t, []string{
		`{"choices":[{"index":0,"delta":{"role":"assistant","content":"Hello"},"finish_reason":null}],"usage":null}`,
		`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":null}`,
	}, chunks)
}

func TestChatStream_Broken(t *testing.T) {
	tests := []struct {
		name    string
		events  string
		wantErr string
	}{
		{"error event before any content", messageStart + "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}}\n\n", "overloaded_error: Overloaded"},
		{"cut before message_stop", messageStart, "unexpected EOF"},
		{"bad JSON", "data: {\n\n", "decode event"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chunks, err := readStream(t, tt.events)

			require.ErrorContains(t, err, tt.wantErr)
			assert.True(t, provider.IsRetryable(err))
			assert.Empty(t, chunks)
		})
	}
}

func TestChatStream_ErrorsBeforeTheStream(t *testing.T) {
	srv, _, _ := fakeAnthropic(t, 529, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`)
	p := New("anthropic", srv.URL, "k", time.Second)

	stream, err := p.ChatStream(context.Background(), streamRequest)
	assert.Nil(t, stream)
	var perr *provider.Error
	require.ErrorAs(t, err, &perr)
	assert.Equal(t, 529, perr.StatusCode)

	_, err = p.ChatStream(context.Background(), api.ChatRequest{Model: "claude-test"})
	require.ErrorAs(t, err, &perr)
	assert.Equal(t, http.StatusBadRequest, perr.StatusCode)
}
