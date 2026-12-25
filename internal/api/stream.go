package api

const ObjectChatChunk = "chat.completion.chunk"

type ChatChunk struct {
	ID      string        `json:"id"`
	Object  string        `json:"object"`  // ObjectChatChunk
	Created int64         `json:"created"` // unix seconds
	Model   string        `json:"model"`
	Choices []ChunkChoice `json:"choices"`
	Usage   *Usage        `json:"usage,omitempty"`
}

type ChunkChoice struct {
	Index        int           `json:"index"`
	Delta        Delta         `json:"delta"`
	FinishReason *FinishReason `json:"finish_reason"`
}

type Delta struct {
	Role      *Role           `json:"role,omitempty"`
	Content   *string         `json:"content,omitempty"`
	ToolCalls []ChunkToolCall `json:"tool_calls,omitempty"`
}

type ChunkToolCall struct {
	Index    int               `json:"index"`
	ID       string            `json:"id,omitempty"`
	Type     ToolType          `json:"type,omitempty"`
	Function ChunkFunctionCall `json:"function"`
}

type ChunkFunctionCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments"`
}
