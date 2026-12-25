package mock

import (
	"io"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/api"
)

type stream struct {
	model string
	words []string
	pos   int
	usage api.Usage
}

// Next returns one word per call, then the usage, then io.EOF.
func (s *stream) Next() (api.ChatChunk, error) {
	if s.pos > len(s.words) {
		return api.ChatChunk{}, io.EOF
	}
	chunk := api.ChatChunk{
		ID:      "mock-1",
		Object:  api.ObjectChatChunk,
		Created: time.Now().Unix(),
		Model:   s.model,
		Choices: []api.ChunkChoice{},
	}

	if s.pos == len(s.words) {
		chunk.Usage = &s.usage
	} else {
		choice := api.ChunkChoice{Delta: api.Delta{Content: &s.words[s.pos]}}
		if s.pos == 0 {
			choice.Delta.Role = new(api.RoleAssistant)
		}
		if s.pos == len(s.words)-1 {
			choice.FinishReason = new(api.FinishStop)
		}
		chunk.Choices = append(chunk.Choices, choice)
	}
	s.pos++
	return chunk, nil
}

func (s *stream) Close() error {
	return nil
}
