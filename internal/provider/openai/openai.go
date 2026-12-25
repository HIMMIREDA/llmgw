package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/api"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

const ProviderType provider.Type = "openai"

var _ provider.Provider = (*Provider)(nil)

type Provider struct {
	name       string
	baseURL    string
	apiKey     string
	httpClient *http.Client
}

type Error struct {
	Error struct {
		Message string  `json:"message"`
		Type    string  `json:"type"`
		Code    *string `json:"code"`
	} `json:"error"`
}

func New(name string, baseURL string, apiKey string, timeout time.Duration) *Provider {
	httpClient := &http.Client{
		Timeout: timeout,
	}

	return &Provider{
		name:       name,
		baseURL:    baseURL,
		apiKey:     apiKey,
		httpClient: httpClient,
	}
}

func (p *Provider) Chat(ctx context.Context, req api.ChatRequest) (api.ChatResponse, error) {
	reqBody, err := json.Marshal(req)
	if err != nil {
		return api.ChatResponse{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return api.ChatResponse{}, fmt.Errorf("openai: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)

	httpResp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return api.ChatResponse{}, fmt.Errorf("openai: %w", err)
	}
	defer httpResp.Body.Close() //nolint:errcheck

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		var e Error
		_ = json.NewDecoder(io.LimitReader(httpResp.Body, 1<<20)).Decode(&e)
		errorMsg := e.Error.Message
		if errorMsg == "" {
			errorMsg = httpResp.Status
		}
		return api.ChatResponse{}, &provider.Error{
			Provider:   p.Name(),
			StatusCode: httpResp.StatusCode,
			Message:    errorMsg,
		}
	}

	var resp api.ChatResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&resp); err != nil {
		return api.ChatResponse{}, fmt.Errorf("openai: decode response: %w", err)
	}

	return resp, nil
}

func (p *Provider) Type() provider.Type {
	return ProviderType
}

func (p *Provider) Name() string {
	return p.name
}

func (p *Provider) ChatStream(ctx context.Context, req api.ChatRequest) (provider.Stream, error) {
	return nil, provider.Error{
		Provider:   p.Name(),
		StatusCode: 400,
		Message:    "stream is not supported yet.",
	}
}
