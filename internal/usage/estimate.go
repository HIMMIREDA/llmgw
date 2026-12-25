package usage

import "github.com/HIMMIREDA/llmgw/internal/api"

const charsPerToken = 4 // rough average for English text

// Estimator guesses the usage of a stream that stopped before the provider sent
// the real numbers. Images are not counted.
type Estimator struct {
	output int // characters received so far
}

// Add counts a chunk. The text itself is not kept.
func (e *Estimator) Add(chunk api.ChatChunk) {
	for _, c := range chunk.Choices {
		if c.Delta.Content != nil {
			e.output += len(*c.Delta.Content)
		}
		for _, tc := range c.Delta.ToolCalls {
			e.output += len(tc.Function.Name) + len(tc.Function.Arguments)
		}
	}
}

func (e *Estimator) Usage(req api.ChatRequest) api.Usage {
	prompt, completion := toTokens(inputChars(req)), toTokens(e.output)
	return api.Usage{PromptTokens: prompt, CompletionTokens: completion, TotalTokens: prompt + completion}
}

func inputChars(req api.ChatRequest) int {
	n := 0
	for _, m := range req.Messages {
		n += len(m.Content.String())
		for _, tc := range m.ToolCalls {
			n += len(tc.Function.Name) + len(tc.Function.Arguments)
		}
	}
	for _, t := range req.Tools {
		n += len(t.Function.Name) + len(t.Function.Description) + len(t.Function.Parameters)
	}
	return n
}

func toTokens(chars int) int {
	return (chars + charsPerToken - 1) / charsPerToken
}
