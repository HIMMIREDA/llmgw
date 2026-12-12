package factory

import (
	"fmt"
	"os"

	"github.com/HIMMIREDA/llmgw/internal/config"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/provider/anthropic"
	"github.com/HIMMIREDA/llmgw/internal/provider/mock"
	"github.com/HIMMIREDA/llmgw/internal/provider/openai"
)

func NewProvider(name string, cfg config.ProviderConfig) (provider.Provider, error) {
	t := provider.Type(cfg.ProviderType)
	if t == "" {
		t = provider.Type(name)
	}
	switch t {
	case mock.ProviderType:
		return mock.New(name), nil
	case openai.ProviderType, anthropic.ProviderType:
		key := os.Getenv(cfg.APIKeyEnv)
		if key == "" {
			return nil, fmt.Errorf("providers.%s: env var %q is empty", name, cfg.APIKeyEnv)
		}
		if cfg.Timeout <= 0 {
			return nil, fmt.Errorf("providers.%s.timeout: must be > 0", name)
		}
		if t == openai.ProviderType {
			return openai.New(name, cfg.BaseURL, key, cfg.Timeout), nil
		}
		return anthropic.New(name, cfg.BaseURL, key, cfg.Timeout), nil
	default:
		return nil, fmt.Errorf("providers.%s: unknown type %q", name, t)
	}
}
