package mock

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
)

func TestChatStream_GivesTheSameAnswerAsChat(t *testing.T) {
	req := api.ChatRequest{
		Model:    "mock-model",
		Messages: []api.Message{{Role: api.RoleUser, Content: api.Content{Text: "hello there"}}},
	}
	p := New("mock")
	want, err := p.Chat(context.Background(), req)
	require.NoError(t, err)

	stream, err := p.ChatStream(context.Background(), req)
	require.NoError(t, err)
	var chunks []api.ChatChunk
	for {
		chunk, err := stream.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		require.NoError(t, err)
		chunks = append(chunks, chunk)
	}
	require.NoError(t, stream.Close())

	require.Len(t, chunks, 6)
	var text strings.Builder
	for i, chunk := range chunks[:5] {
		require.Len(t, chunk.Choices, 1)
		text.WriteString(*chunk.Choices[0].Delta.Content)
		assert.Equal(t, i == 0, chunk.Choices[0].Delta.Role != nil)
		assert.Equal(t, i == 4, chunk.Choices[0].FinishReason != nil)
		assert.Nil(t, chunk.Usage)
	}
	assert.Equal(t, want.Choices[0].Message.Content.Text, text.String())

	assert.NotNil(t, chunks[5].Choices)
	assert.Empty(t, chunks[5].Choices)
	assert.Equal(t, &want.Usage, chunks[5].Usage)
}
