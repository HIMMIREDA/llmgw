package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validYAML = `
server:
  host: localhost
  port: 8080
  readHeaderTimeout: 5
providers:
  openai:
    baseURL: https://api.openai.com/v1
    apiKeyEnv: TEST_OPENAI_KEY
    timeout: 30s
    prices:
      gpt-4o-mini: { input: 0.15, output: 0.60 }
  mock:
    prices:
      gpt-4o-mini: { input: 0, output: 0 }
routes:
  gpt-4o-mini: [openai, mock]
clientKeys:
  - { name: dev, keyHash: ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40 }
`

func TestParseValid(t *testing.T) {
	t.Setenv("TEST_OPENAI_KEY", "sk-test-123")

	cfg, err := Parse([]byte(validYAML))
	require.NoError(t, err)

	assert.Equal(t, 8080, cfg.Server.Port)
	assert.Equal(t, 30*time.Second, cfg.Providers["openai"].Timeout, `"30s" must decode into a time.Duration`)
	assert.Equal(t, []string{"openai", "mock"}, cfg.Routes["gpt-4o-mini"], "route order is the fallback order")
	assert.InDelta(t, 0.60, cfg.Providers["openai"].Prices["gpt-4o-mini"].Output, 1e-9)
	require.Len(t, cfg.ClientKeys, 1)
	assert.Equal(t, "dev", cfg.ClientKeys[0].Name)
	assert.Equal(t, "ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40", cfg.ClientKeys[0].KeyHash)
}

func TestParseInvalid(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string // validYAML with one change
		setKey  bool   // whether TEST_OPENAI_KEY is set
		wantErr []string
	}{
		{
			name:    "keyHash too short",
			yaml:    strings.Replace(validYAML, "ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40", "abc123", 1),
			setKey:  true,
			wantErr: []string{"clientKeys.dev.keyHash"},
		},
		{
			name:    "keyHash not hex",
			yaml:    strings.Replace(validYAML, "ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40", strings.Repeat("z", 64), 1),
			setKey:  true,
			wantErr: []string{"clientKeys.dev.keyHash"},
		},
		{
			name:    "keyHash uppercase",
			yaml:    strings.Replace(validYAML, "ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40", strings.ToUpper("ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40"), 1),
			setKey:  true,
			wantErr: []string{"clientKeys.dev.keyHash"},
		},
		{
			name:    "raw key instead of hash (old format)",
			yaml:    strings.Replace(validYAML, "keyHash: ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40", "key: sk-llmgw-test-123", 1),
			setKey:  true,
			wantErr: []string{"key"},
		},
		{
			name: "duplicate client name and hash",
			yaml: strings.Replace(validYAML, "  - { name: dev, keyHash: ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40 }",
				"  - { name: dev, keyHash: ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40 }\n  - { name: dev, keyHash: ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40 }", 1),
			setKey:  true,
			wantErr: []string{"duplicate name", "same key as another client"},
		},
		{
			name:    "port too high",
			yaml:    strings.Replace(validYAML, "port: 8080", "port: 70000", 1),
			setKey:  true,
			wantErr: []string{"server.port"},
		},
		{
			name:    "port zero",
			yaml:    strings.Replace(validYAML, "port: 8080", "port: 0", 1),
			setKey:  true,
			wantErr: []string{"server.port"},
		},
		{
			name:    "readHeaderTimeout zero",
			yaml:    strings.Replace(validYAML, "readHeaderTimeout: 5", "readHeaderTimeout: 0", 1),
			setKey:  true,
			wantErr: []string{"server.readHeaderTimeout"},
		},
		{
			name:    "route to unknown provider",
			yaml:    strings.Replace(validYAML, "[openai, mock]", "[openia, mock]", 1),
			setKey:  true,
			wantErr: []string{`routes.gpt-4o-mini: unknown provider "openia"`},
		},
		{
			name:    "route with no providers",
			yaml:    strings.Replace(validYAML, "[openai, mock]", "[]", 1),
			setKey:  true,
			wantErr: []string{"routes.gpt-4o-mini: needs at least one provider"},
		},
		{
			name:    "unknown field (typo)",
			yaml:    strings.Replace(validYAML, "readHeaderTimeout: 5", "readHeaderTimout: 5", 1),
			setKey:  true,
			wantErr: []string{"readHeaderTimout"},
		},
		{
			name:    "bad duration",
			yaml:    strings.Replace(validYAML, "timeout: 30s", "timeout: soon", 1),
			setKey:  true,
			wantErr: []string{"decode config file"},
		},
		{
			name:   "two problems reported together",
			yaml:   strings.Replace(strings.Replace(validYAML, "port: 8080", "port: 0", 1), "[openai, mock]", "[openia]", 1),
			setKey: true,
			wantErr: []string{
				"server.port",
				`unknown provider "openia"`,
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setKey {
				t.Setenv("TEST_OPENAI_KEY", "sk-test-123")
			} else {
				t.Setenv("TEST_OPENAI_KEY", "")
			}

			_, err := Parse([]byte(tt.yaml))
			require.Error(t, err)
			for _, want := range tt.wantErr {
				assert.ErrorContains(t, err, want)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	t.Setenv("TEST_OPENAI_KEY", "sk-test-123")

	t.Run("reads a file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml") // auto-deleted after the test
		require.NoError(t, os.WriteFile(path, []byte(validYAML), 0o600))

		cfg, err := Load(path)
		require.NoError(t, err)
		assert.Equal(t, 8080, cfg.Server.Port)
	})

	t.Run("missing file", func(t *testing.T) {
		_, err := Load(filepath.Join(t.TempDir(), "nope.yaml"))
		require.Error(t, err)
		assert.ErrorIs(t, err, os.ErrNotExist, "Load must wrap the os error so callers can use errors.Is")
	})
}

func TestParseCache(t *testing.T) {
	t.Setenv("TEST_OPENAI_KEY", "sk-test-123")

	t.Run("no section means no cache", func(t *testing.T) {
		cfg, err := Parse([]byte(validYAML))
		require.NoError(t, err)
		assert.Nil(t, cfg.Cache)
	})

	t.Run("ttl defaults to 1h", func(t *testing.T) {
		cfg, err := Parse([]byte(validYAML + "cache:\n  redisURL: redis://localhost:6379/0\n"))
		require.NoError(t, err)
		require.NotNil(t, cfg.Cache)
		assert.Equal(t, "redis://localhost:6379/0", cfg.Cache.RedisURL)
		assert.Equal(t, time.Hour, cfg.Cache.TTL)
	})

	t.Run("explicit ttl", func(t *testing.T) {
		cfg, err := Parse([]byte(validYAML + "cache:\n  redisURL: redis://localhost:6379/0\n  ttl: 10m\n"))
		require.NoError(t, err)
		assert.Equal(t, 10*time.Minute, cfg.Cache.TTL)
	})

	invalid := []struct {
		name    string
		section string
		wantErr string
	}{
		{"missing redisURL", "cache:\n  ttl: 1h\n", "cache.redisURL"},
		{"negative ttl", "cache:\n  redisURL: redis://localhost:6379/0\n  ttl: -1m\n", "cache.ttl"},
		{"unknown field", "cache:\n  redisUrl: redis://localhost:6379/0\n", "redisUrl"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(validYAML + tt.section))
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestParseRateLimit(t *testing.T) {
	t.Setenv("TEST_OPENAI_KEY", "sk-test-123")
	const devKey = "  - { name: dev, keyHash: ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40 }"
	withLimit := func(limit string) string {
		return strings.Replace(validYAML, devKey,
			"  - name: dev\n    keyHash: ad563f0eb011bcc37400e7e26e6ab1a42e14b4c6c11ce96975e2f36ccdd2db40\n    rateLimit: "+limit, 1)
	}

	t.Run("no rateLimit means unlimited", func(t *testing.T) {
		cfg, err := Parse([]byte(validYAML))
		require.NoError(t, err)
		assert.Nil(t, cfg.ClientKeys[0].RateLimit)
	})

	t.Run("explicit values", func(t *testing.T) {
		cfg, err := Parse([]byte(withLimit("{ requestsPerMinute: 60, burst: 10 }")))
		require.NoError(t, err)
		require.NotNil(t, cfg.ClientKeys[0].RateLimit)
		assert.Equal(t, 60, cfg.ClientKeys[0].RateLimit.RequestsPerMinute)
		assert.Equal(t, 10, cfg.ClientKeys[0].RateLimit.Burst)
	})

	t.Run("burst defaults to requestsPerMinute", func(t *testing.T) {
		cfg, err := Parse([]byte(withLimit("{ requestsPerMinute: 30 }")))
		require.NoError(t, err)
		assert.Equal(t, 30, cfg.ClientKeys[0].RateLimit.Burst)
	})

	invalid := []struct {
		name    string
		limit   string
		wantErr string
	}{
		{"zero rpm", "{ requestsPerMinute: 0, burst: 5 }", "clientKeys.dev.rateLimit.requestsPerMinute"},
		{"negative rpm", "{ requestsPerMinute: -1 }", "clientKeys.dev.rateLimit.requestsPerMinute"},
		{"negative burst", "{ requestsPerMinute: 10, burst: -1 }", "clientKeys.dev.rateLimit.burst"},
		{"unknown field", "{ rpm: 10 }", "rpm"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(withLimit(tt.limit)))
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestParseUsageAndPrices(t *testing.T) {
	t.Setenv("TEST_OPENAI_KEY", "sk-test-123")

	t.Run("no usage section", func(t *testing.T) {
		cfg, err := Parse([]byte(validYAML))
		require.NoError(t, err)
		assert.Nil(t, cfg.Usage)
	})

	t.Run("usage section", func(t *testing.T) {
		cfg, err := Parse([]byte(validYAML + "usage:\n  postgresURL: postgres://u:p@localhost:5432/llmgw\n"))
		require.NoError(t, err)
		require.NotNil(t, cfg.Usage)
		assert.Equal(t, "postgres://u:p@localhost:5432/llmgw", cfg.Usage.PostgresURL)
	})

	invalid := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{"usage without url", validYAML + "usage: {}\n", "usage.postgresURL"},
		{"routed model without price", strings.Replace(validYAML, "      gpt-4o-mini: { input: 0, output: 0 }\n", "      other: { input: 0, output: 0 }\n", 1), `providers.mock: needs prices for "gpt-4o-mini"`},
		{"negative input price", strings.Replace(validYAML, "{ input: 0.15, output: 0.60 }", "{ input: -1, output: 0.60 }", 1), "providers.openai.prices.gpt-4o-mini.input"},
		{"negative output price", strings.Replace(validYAML, "{ input: 0.15, output: 0.60 }", "{ input: 0.15, output: -1 }", 1), "providers.openai.prices.gpt-4o-mini.output"},
		{"old top-level prices", validYAML + "prices:\n  gpt-4o-mini: { input: 1, output: 1 }\n", "prices"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.yaml))
			require.Error(t, err)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}
