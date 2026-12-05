package config

import (
	"bytes"
	"fmt"
	"os"

	"go.yaml.in/yaml/v4"
)

const yamlFileName = "config.yaml"

type Config struct {
	Server struct {
		Port              int    `yaml:"port"`
		Host              string `yaml:"host"`
		ReadHeaderTimeout int    `yaml:"readHeaderTimeout"`
	} `yaml:"server"`
}

// singleton (optional)
// var GetConfig = sync.OnceValues(loadConfig)

func LoadConfig() (Config, error) {
	path := os.Getenv("CONFIG_PATH")
	if path == "" {
		path = yamlFileName
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config file %q: %w", path, err)
	}

	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config file %q: %w", path, err)
	}

	if cfg.Server.Port <= 0 || cfg.Server.Port > 65535 {
		return Config{}, fmt.Errorf("invalid server.port: %d", cfg.Server.Port)
	}
	if cfg.Server.ReadHeaderTimeout <= 0 {
		return Config{}, fmt.Errorf("invalid server.readHeaderTimeout: %d", cfg.Server.ReadHeaderTimeout)
	}

	return cfg, nil
}
