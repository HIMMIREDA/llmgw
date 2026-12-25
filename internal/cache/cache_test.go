package cache

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/api"
)

func TestKey(t *testing.T) {
	temp := func(v float64) *float64 { return &v }
	base := func() api.ChatRequest {
		return api.ChatRequest{
			Model:    "m",
			Messages: []api.Message{{Role: api.RoleUser, Content: api.Content{Text: "hi"}}},
		}
	}
	baseKey, err := Key("alice", base())
	require.NoError(t, err)

	t.Run("same input gives the same key", func(t *testing.T) {
		k, err := Key("alice", base())
		require.NoError(t, err)
		assert.Equal(t, baseKey, k)
	})

	t.Run("format", func(t *testing.T) {
		assert.True(t, strings.HasPrefix(baseKey, "llmgw:chat:"))
		assert.Len(t, strings.TrimPrefix(baseKey, "llmgw:chat:"), 64)
	})

	tests := []struct {
		name   string
		client string
		change func(*api.ChatRequest)
	}{
		{"other client", "bob", func(*api.ChatRequest) {}},
		{"other model", "alice", func(r *api.ChatRequest) { r.Model = "m2" }},
		{"other message", "alice", func(r *api.ChatRequest) { r.Messages[0].Content.Text = "hello" }},
		{"extra message", "alice", func(r *api.ChatRequest) {
			r.Messages = append(r.Messages, api.Message{Role: api.RoleUser, Content: api.Content{Text: "hi"}})
		}},
		{"temperature set", "alice", func(r *api.ChatRequest) { r.Temperature = temp(0.5) }},
	}
	for _, tt := range tests {
		t.Run(tt.name+" gives a different key", func(t *testing.T) {
			req := base()
			tt.change(&req)
			k, err := Key(tt.client, req)
			require.NoError(t, err)
			assert.NotEqual(t, baseKey, k)
		})
	}
}

func BenchmarkKey(b *testing.B) {
	chatRequest := api.ChatRequest{
		Model:    "m",
		Messages: []api.Message{{Role: api.RoleUser, Content: api.Content{Text: "hi"}}},
	}

	for b.Loop() {
		_, _ = Key("alice", chatRequest)
	}
}
