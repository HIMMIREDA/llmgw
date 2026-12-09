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

func NewProvider(providerName string, config config.ProviderConfig) (provider.Provider, error) {
	switch providerName {
	case mock.ProviderName:
		return mock.New(), nil
	case openai.ProviderName:
		return openai.New(config.BaseURL, os.Getenv(config.APIKeyEnv), config.Timeout), nil
	case anthropic.ProviderName:
		return anthropic.New(config.BaseURL, os.Getenv(config.APIKeyEnv), config.Timeout), nil
	default:
		return nil, fmt.Errorf(`provider "%s" not supported`, providerName)
	}
}
