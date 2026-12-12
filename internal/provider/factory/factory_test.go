package factory

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/HIMMIREDA/llmgw/internal/config"
	"github.com/HIMMIREDA/llmgw/internal/provider"
)

func TestNewProvider(t *testing.T) {
	t.Setenv("TEST_KEY", "sk-test")
	ok := config.ProviderConfig{APIKeyEnv: "TEST_KEY", Timeout: time.Second}

	tests := []struct {
		name     string
		provName string
		cfg      config.ProviderConfig
		wantType provider.Type
		wantErr  string
	}{
		{"type from name: mock", "mock", config.ProviderConfig{}, "mock", ""},
		{"type from name: openai", "openai", ok, "openai", ""},
		{"type from name: anthropic", "anthropic", ok, "anthropic", ""},
		{"explicit type wins over name", "openai", withType(ok, "anthropic"), "anthropic", ""},
		{"custom name with type", "lmstudio", withType(ok, "openai"), "openai", ""},
		{"unknown type", "lmstudio", ok, "", `unknown type "lmstudio"`},
		{"missing key", "openai", config.ProviderConfig{APIKeyEnv: "NOPE_NOT_SET", Timeout: time.Second}, "", "NOPE_NOT_SET"},
		{"missing timeout", "openai", config.ProviderConfig{APIKeyEnv: "TEST_KEY"}, "", "timeout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := NewProvider(tt.provName, tt.cfg)
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantType, p.Type())
			assert.Equal(t, tt.provName, p.Name(), "Name is the config key, not the type")
		})
	}
}

func withType(c config.ProviderConfig, t string) config.ProviderConfig {
	c.ProviderType = t
	return c
}
