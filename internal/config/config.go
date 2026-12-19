package config

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"time"

	"go.yaml.in/yaml/v4"
)

const yamlFileName = "config.yaml"

type Config struct {
	Server     ServerConfig              `yaml:"server"`
	Providers  map[string]ProviderConfig `yaml:"providers"`
	Routes     map[string][]string       `yaml:"routes"`
	ClientKeys []ClientKey               `yaml:"clientKeys"`
	Cache      *CacheConfig              `yaml:"cache"`
	Usage      *UsageConfig              `yaml:"usage"`
}

type ServerConfig struct {
	Port              int    `yaml:"port"`
	Host              string `yaml:"host"`
	ReadHeaderTimeout int    `yaml:"readHeaderTimeout"`
}

type ProviderConfig struct {
	ProviderType string           `yaml:"type,omitempty"`
	BaseURL      string           `yaml:"baseURL"`
	APIKeyEnv    string           `yaml:"apiKeyEnv"`
	Timeout      time.Duration    `yaml:"timeout"`
	Prices       map[string]Price `yaml:"prices"`
}

type UsageConfig struct {
	PostgresURL string `yaml:"postgresURL"`
}
type Price struct {
	Input  float64 `yaml:"input"`
	Output float64 `yaml:"output"`
}

type ClientKey struct {
	Name      string     `yaml:"name"`
	KeyHash   string     `yaml:"keyHash"`
	RateLimit *RateLimit `yaml:"rateLimit,omitempty"`
}

type RateLimit struct {
	RequestsPerMinute int `yaml:"requestsPerMinute"`
	Burst             int `yaml:"burst"`
}

type CacheConfig struct {
	RedisURL string        `yaml:"redisURL,omitempty"`
	TTL      time.Duration `yaml:"ttl,omitempty"`
}

// singleton (optional)
// var GetConfig = sync.OnceValues(loadConfig)

func Load(path string) (Config, error) {
	if path == "" {
		path = yamlFileName
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config file %q: %w", path, err)
	}

	cfg, err := Parse(data)
	if err != nil {
		return Config{}, fmt.Errorf("parse config file %q: %w", path, err)
	}

	return cfg, nil
}

func Parse(data []byte) (Config, error) {
	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config file: %w", err)
	}
	applyDefaults(&cfg)
	err := validate(cfg)
	if err != nil {
		return Config{}, fmt.Errorf("validate config file: %w", err)
	}
	return cfg, nil
}

func applyDefaults(conf *Config) {
	if conf.Cache != nil && conf.Cache.TTL == 0 {
		conf.Cache.TTL = time.Hour
	}
	for i := range conf.ClientKeys {
		ck := &conf.ClientKeys[i]
		if ck.RateLimit != nil && ck.RateLimit.Burst == 0 {
			ck.RateLimit.Burst = ck.RateLimit.RequestsPerMinute
		}
	}
}

func validate(cfg Config) error {
	var errs []error

	if cfg.Server.Port < 1 || cfg.Server.Port > 65535 {
		errs = append(errs, fmt.Errorf("server.port: must be 1-65535, got %d", cfg.Server.Port))
	}
	if cfg.Server.ReadHeaderTimeout <= 0 {
		errs = append(errs, fmt.Errorf("server.readHeaderTimeout: must be > 0, got %d", cfg.Server.ReadHeaderTimeout))
	}

	for _, model := range slices.Sorted(maps.Keys(cfg.Routes)) {
		providers := cfg.Routes[model]
		if len(providers) == 0 {
			errs = append(errs, fmt.Errorf("routes.%s: needs at least one provider", model))
		}
		for _, name := range providers {
			if _, ok := cfg.Providers[name]; !ok {
				errs = append(errs, fmt.Errorf("routes.%s: unknown provider %q", model, name))
				continue
			}
			if _, ok := cfg.Providers[name].Prices[model]; !ok {
				errs = append(errs, fmt.Errorf("providers.%s: needs prices for %q", name, model))
			}
		}
	}

	for providerName, provider := range cfg.Providers {
		for modelName, price := range provider.Prices {
			if price.Input < 0 {
				errs = append(errs, fmt.Errorf("providers.%s.prices.%s.input: must be >= 0", providerName, modelName))
			}
			if price.Output < 0 {
				errs = append(errs, fmt.Errorf("providers.%s.prices.%s.output: must be >= 0", providerName, modelName))
			}
		}
	}

	seenNames := make(map[string]bool)
	seenHashes := make(map[string]bool)
	for i, ck := range cfg.ClientKeys {
		if ck.Name == "" {
			errs = append(errs, fmt.Errorf("clientKeys[%d].name: required", i))
		} else if seenNames[ck.Name] {
			errs = append(errs, fmt.Errorf("clientKeys.%s: duplicate name", ck.Name))
		}
		seenNames[ck.Name] = true

		if !isSHA256Hex(ck.KeyHash) {
			errs = append(errs, fmt.Errorf("clientKeys.%s.keyHash: must be a sha256 hash, 64 lowercase hex chars (echo -n \"sk-...\" | sha256sum)", ck.Name))
			continue
		}
		if seenHashes[ck.KeyHash] {
			errs = append(errs, fmt.Errorf("clientKeys.%s.keyHash: same key as another client", ck.Name))
		}
		seenHashes[ck.KeyHash] = true

		if ck.RateLimit != nil {
			if ck.RateLimit.RequestsPerMinute < 1 {
				errs = append(errs, fmt.Errorf("clientKeys.%s.rateLimit.requestsPerMinute: must be > 0", ck.Name))
			}
			if ck.RateLimit.Burst < 0 {
				errs = append(errs, fmt.Errorf("clientKeys.%s.rateLimit.burst: must be >= 0", ck.Name))
			}
		}
	}

	if cfg.Cache != nil && cfg.Cache.RedisURL == "" {
		errs = append(errs, fmt.Errorf("cache.redisURL: cannot be empty"))
	}
	if cfg.Cache != nil && cfg.Cache.TTL <= 0 {
		errs = append(errs, fmt.Errorf("cache.ttl: must be > 0"))
	}

	if cfg.Usage != nil && cfg.Usage.PostgresURL == "" {
		errs = append(errs, fmt.Errorf("usage.postgresURL: cannot be empty"))
	}

	return errors.Join(errs...)
}

// Uppercase is rejected because Auth compares against lowercase hex.
func isSHA256Hex(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
