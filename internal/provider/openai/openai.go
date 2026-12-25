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
	timeout    time.Duration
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
		timeout:    timeout,
		httpClient: httpClient,
	}
}

func (p *Provider) Chat(ctx context.Context, req api.ChatRequest) (api.ChatResponse, error) {
	httpReq, err := p.newRequest(ctx, req)
	if err != nil {
		return api.ChatResponse{}, err
	}

	httpResp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return api.ChatResponse{}, fmt.Errorf("openai: %w", err)
	}
	defer httpResp.Body.Close() //nolint:errcheck

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return api.ChatResponse{}, p.decodeError(httpResp)
	}

	var resp api.ChatResponse
	if err := json.NewDecoder(httpResp.Body).Decode(&resp); err != nil {
		return api.ChatResponse{}, fmt.Errorf("openai: decode response: %w", err)
	}

	return resp, nil
}

func (p *Provider) newRequest(ctx context.Context, req api.ChatRequest) (*http.Request, error) {
	reqBody, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("openai: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(reqBody))
	if err != nil {
		return nil, fmt.Errorf("openai: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.apiKey)
	return httpReq, nil
}

func (p *Provider) decodeError(resp *http.Response) error {
	var e Error
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&e)
	errorMsg := e.Error.Message
	if errorMsg == "" {
		errorMsg = resp.Status
	}
	return &provider.Error{
		Provider:   p.Name(),
		StatusCode: resp.StatusCode,
		Message:    errorMsg,
	}
}

func (p *Provider) Type() provider.Type {
	return ProviderType
}

func (p *Provider) Name() string {
	return p.name
}
