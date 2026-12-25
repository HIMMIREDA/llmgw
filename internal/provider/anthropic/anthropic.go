package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

const (
	ProviderType provider.Type = "anthropic"

	DefaultBaseURL   = "https://api.anthropic.com/v1"
	APIVersion       = "2026-10-21"
	DefaultMaxTokens = 4096

	maxErrorBody = 1 << 20
)

type Provider struct {
	name       string
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

var _ provider.Provider = (*Provider)(nil)

func New(name string, baseURL, apiKey string, timeout time.Duration) *Provider {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Provider{
		name:       name,
		baseURL:    strings.TrimSuffix(baseURL, "/"),
		apiKey:     apiKey,
		httpClient: &http.Client{Timeout: timeout},
	}
}

func (p *Provider) Type() provider.Type { return ProviderType }

func (p *Provider) Name() string { return p.name }

func (p *Provider) Chat(ctx context.Context, req api.ChatRequest) (api.ChatResponse, error) {
	if req.Stream {
		return api.ChatResponse{}, &provider.Error{Provider: p.Name(), StatusCode: http.StatusBadRequest, Message: "stream is not supported yet"}
	}

	body, err := toAnthropicRequest(req)
	if err != nil {
		return api.ChatResponse{}, &provider.Error{Provider: p.Name(), StatusCode: http.StatusBadRequest, Message: err.Error()}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return api.ChatResponse{}, fmt.Errorf("anthropic: marshal request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/messages", bytes.NewReader(payload))
	if err != nil {
		return api.ChatResponse{}, fmt.Errorf("anthropic: build request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", p.apiKey)
	httpReq.Header.Set("anthropic-version", APIVersion)

	httpResp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return api.ChatResponse{}, fmt.Errorf("anthropic: %w", err)
	}
	defer httpResp.Body.Close() //nolint:errcheck

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return api.ChatResponse{}, decodeError(p.Name(), httpResp)
	}

	var out messagesResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&out); err != nil {
		return api.ChatResponse{}, fmt.Errorf("anthropic: decode response: %w", err)
	}
	return toChatResponse(out), nil
}

func decodeError(providerName string, resp *http.Response) error {
	var e errorResponse
	_ = json.NewDecoder(io.LimitReader(resp.Body, maxErrorBody)).Decode(&e)
	msg := e.Error.Message
	if msg == "" {
		msg = resp.Status
	}
	return &provider.Error{Provider: providerName, StatusCode: resp.StatusCode, Message: msg}
}

type messagesRequest struct {
	Model      string           `json:"model"`
	MaxTokens  int              `json:"max_tokens"`
	System     string           `json:"system,omitempty"`
	Messages   []message        `json:"messages"`
	Tools      []tool           `json:"tools,omitempty"`
	ToolChoice *toolChoice      `json:"tool_choice,omitempty"`
	Metadata   *requestMetadata `json:"metadata,omitempty"`
}

type requestMetadata struct {
	UserID string `json:"user_id,omitempty"`
}

type message struct {
	Role    string         `json:"role"` // "user" | "assistant"
	Content []contentBlock `json:"content"`
}

type contentBlock struct {
	Type string `json:"type"` // text | image | tool_use | tool_result

	Text string `json:"text,omitempty"` // text

	Source *imageSource `json:"source,omitempty"` // image

	ID    string          `json:"id,omitempty"`    // tool_use
	Name  string          `json:"name,omitempty"`  // tool_use
	Input json.RawMessage `json:"input,omitempty"` // tool_use

	ToolUseID string `json:"tool_use_id,omitempty"` // tool_result
	Content   string `json:"content,omitempty"`     // tool_result
}

type imageSource struct {
	Type      string `json:"type"` // "base64" | "url"
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type toolChoice struct {
	Type                   string `json:"type"` // auto | any | tool | none
	Name                   string `json:"name,omitempty"`
	DisableParallelToolUse bool   `json:"disable_parallel_tool_use,omitempty"`
}

type messagesResponse struct {
	ID         string         `json:"id"`
	Model      string         `json:"model"`
	Content    []contentBlock `json:"content"`
	StopReason string         `json:"stop_reason"`
	Usage      struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

type errorResponse struct {
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

func toAnthropicRequest(req api.ChatRequest) (messagesRequest, error) {
	out := messagesRequest{
		Model:     req.Model,
		MaxTokens: DefaultMaxTokens,
	}
	if limit := req.TokenLimit(); limit != nil {
		out.MaxTokens = *limit
	}
	if req.SafetyIdentifier != "" {
		out.Metadata = &requestMetadata{UserID: req.SafetyIdentifier}
	}

	var system []string
	for i, m := range req.Messages {
		switch m.Role {
		case api.RoleSystem, api.RoleDeveloper:
			system = append(system, m.Content.String())

		case api.RoleUser:
			blocks, err := toBlocks(m.Content)
			if err != nil {
				return messagesRequest{}, fmt.Errorf("messages[%d]: %w", i, err)
			}
			out.Messages = appendMessage(out.Messages, "user", blocks)

		case api.RoleAssistant:
			blocks, err := toBlocks(m.Content)
			if err != nil {
				return messagesRequest{}, fmt.Errorf("messages[%d]: %w", i, err)
			}
			for _, tc := range m.ToolCalls {
				input := json.RawMessage(tc.Function.Arguments)
				if strings.TrimSpace(tc.Function.Arguments) == "" {
					input = json.RawMessage("{}")
				}
				if !json.Valid(input) {
					return messagesRequest{}, fmt.Errorf("messages[%d]: tool call %q: arguments are not valid JSON", i, tc.ID)
				}
				blocks = append(blocks, contentBlock{Type: "tool_use", ID: tc.ID, Name: tc.Function.Name, Input: input})
			}
			out.Messages = appendMessage(out.Messages, "assistant", blocks)

		case api.RoleTool:
			if m.ToolCallID == "" {
				return messagesRequest{}, fmt.Errorf("messages[%d]: tool message needs tool_call_id", i)
			}
			block := contentBlock{Type: "tool_result", ToolUseID: m.ToolCallID, Content: m.Content.String()}
			out.Messages = appendMessage(out.Messages, "user", []contentBlock{block})

		default:
			return messagesRequest{}, fmt.Errorf("messages[%d]: role %q is not supported", i, m.Role)
		}
	}
	out.System = strings.Join(system, "\n\n")

	if len(out.Messages) == 0 {
		return messagesRequest{}, errors.New("at least one user or assistant message is required")
	}

	for _, t := range req.Tools {
		schema := t.Function.Parameters
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		out.Tools = append(out.Tools, tool{Name: t.Function.Name, Description: t.Function.Description, InputSchema: schema})
	}

	tc, err := toToolChoice(req.ToolChoice, req.ParallelToolCalls)
	if err != nil {
		return messagesRequest{}, err
	}
	out.ToolChoice = tc
	return out, nil
}

func appendMessage(msgs []message, role string, blocks []contentBlock) []message {
	if len(blocks) == 0 {
		return msgs
	}
	if n := len(msgs); n > 0 && msgs[n-1].Role == role {
		msgs[n-1].Content = append(msgs[n-1].Content, blocks...)
		return msgs
	}
	return append(msgs, message{Role: role, Content: blocks})
}

func toBlocks(c api.Content) ([]contentBlock, error) {
	if c.Parts == nil {
		if c.Text == "" {
			return nil, nil
		}
		return []contentBlock{{Type: "text", Text: c.Text}}, nil
	}

	blocks := make([]contentBlock, 0, len(c.Parts))
	for _, part := range c.Parts {
		switch part.Type {
		case api.ContentPartText:
			blocks = append(blocks, contentBlock{Type: "text", Text: part.Text})
		case api.ContentPartImageURL:
			if part.ImageURL == nil {
				return nil, errors.New("image_url part without image_url")
			}
			src, err := toImageSource(part.ImageURL.URL)
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, contentBlock{Type: "image", Source: src})
		default:
			return nil, fmt.Errorf("content part type %q is not supported", part.Type)
		}
	}
	return blocks, nil
}

func toImageSource(url string) (*imageSource, error) {
	rest, ok := strings.CutPrefix(url, "data:")
	if !ok {
		return &imageSource{Type: "url", URL: url}, nil
	}
	meta, data, ok := strings.Cut(rest, ",")
	mediaType, isBase64 := strings.CutSuffix(meta, ";base64")
	if !ok || !isBase64 || mediaType == "" {
		return nil, errors.New("image data URL must look like data:<media type>;base64,<data>")
	}
	return &imageSource{Type: "base64", MediaType: mediaType, Data: data}, nil
}

func toToolChoice(raw json.RawMessage, parallel *bool) (*toolChoice, error) {
	disableParallel := parallel != nil && !*parallel
	if len(raw) == 0 || string(raw) == "null" {
		if disableParallel {
			return &toolChoice{Type: "auto", DisableParallelToolUse: true}, nil
		}
		return nil, nil
	}

	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		switch s {
		case "auto":
			return &toolChoice{Type: "auto", DisableParallelToolUse: disableParallel}, nil
		case "required":
			return &toolChoice{Type: "any", DisableParallelToolUse: disableParallel}, nil
		case "none":
			return &toolChoice{Type: "none"}, nil
		default:
			return nil, fmt.Errorf("tool_choice %q is not supported", s)
		}
	}

	var obj struct {
		Type     string `json:"type"`
		Function struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil || obj.Function.Name == "" {
		return nil, errors.New(`tool_choice must be "none", "auto", "required" or {"type":"function","function":{"name":...}}`)
	}
	return &toolChoice{Type: "tool", Name: obj.Function.Name, DisableParallelToolUse: disableParallel}, nil
}

func toChatResponse(r messagesResponse) api.ChatResponse {
	msg := api.Message{Role: api.RoleAssistant}
	var text strings.Builder
	for _, b := range r.Content {
		switch b.Type {
		case "text":
			text.WriteString(b.Text)
		case "tool_use":
			args := string(b.Input)
			if args == "" {
				args = "{}"
			}
			msg.ToolCalls = append(msg.ToolCalls, api.ToolCall{
				ID:       b.ID,
				Type:     api.ToolTypeFunction,
				Function: api.FunctionCall{Name: b.Name, Arguments: args},
			})
		default:
		}
	}
	msg.Content = api.Content{Text: text.String()}

	return api.ChatResponse{
		ID:      r.ID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   r.Model,
		Choices: []api.Choice{{Index: 0, Message: msg, FinishReason: toFinishReason(r.StopReason)}},
		Usage: api.Usage{
			PromptTokens:     r.Usage.InputTokens,
			CompletionTokens: r.Usage.OutputTokens,
			TotalTokens:      r.Usage.InputTokens + r.Usage.OutputTokens,
		},
	}
}

func toFinishReason(stopReason string) api.FinishReason {
	switch stopReason {
	case "max_tokens", "model_context_window_exceeded":
		return api.FinishLength
	case "tool_use":
		return api.FinishToolCalls
	case "refusal":
		return api.FinishContentFilter
	default: // end_turn, stop_sequence, pause_turn
		return api.FinishStop
	}
}

func (p *Provider) ChatStream(ctx context.Context, req api.ChatRequest) (provider.Stream, error) {
	return nil, provider.Error{
		Provider:   p.Name(),
		StatusCode: 400,
		Message:    "stream is not supported yet.",
	}
}
