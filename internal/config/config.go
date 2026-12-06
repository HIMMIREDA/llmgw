package config

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"

	"go.yaml.in/yaml/v4"
)

const yamlFileName = "config.yaml"

type Config struct {
	Server     ServerConfig              `yaml:"server"`
	Providers  map[string]ProviderConfig `yaml:"providers"`
	Routes     map[string][]string       `yaml:"routes"`
	Prices     map[string]Price          `yaml:"prices"`
	ClientKeys []ClientKey               `yaml:"clientKeys"`
}

type ServerConfig struct {
	Port              int    `yaml:"port"`
	Host              string `yaml:"host"`
	ReadHeaderTimeout int    `yaml:"readHeaderTimeout"`
}

type ProviderConfig struct {
	BaseURL   string        `yaml:"baseURL"`
	APIKeyEnv string        `yaml:"apiKeyEnv"`
	Timeout   time.Duration `yaml:"timeout"`
}

type Price struct {
	Input  float64 `yaml:"input"`
	Output float64 `yaml:"output"`
}

type ClientKey struct {
	Name string `yaml:"name"`
	Key  string `yaml:"key"`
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
	err := validate(cfg)
	if err != nil {
		return Config{}, fmt.Errorf("validate config file: %w", err)
	}
	return cfg, nil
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
			}
		}
	}

	for _, name := range slices.Sorted(maps.Keys(cfg.Providers)) {
		p := cfg.Providers[name]
		if name == "mock" {
			continue
		}
		if p.APIKeyEnv == "" {
			errs = append(errs, fmt.Errorf("providers.%s.apiKeyEnv: required", name))
		} else if os.Getenv(p.APIKeyEnv) == "" {
			errs = append(errs, fmt.Errorf("providers.%s: env var %s is not set", name, p.APIKeyEnv))
		}
		if p.Timeout <= 0 {
			errs = append(errs, fmt.Errorf("providers.%s.timeout: must be > 0", name))
		}
	}

	return errors.Join(errs...)
}
