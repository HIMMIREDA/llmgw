package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/cache"
	"github.com/HIMMIREDA/llmgw/internal/config"
	"github.com/HIMMIREDA/llmgw/internal/metric"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/provider/factory"
	"github.com/HIMMIREDA/llmgw/internal/provider/instrument"
	"github.com/HIMMIREDA/llmgw/internal/ratelimit"
	"github.com/HIMMIREDA/llmgw/internal/usage"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/redis/go-redis/v9"
)

func buildModelProviders(conf config.Config, metrics *metric.Metrics) (map[string][]provider.Provider, error) {
	var providers = make(map[string]provider.Provider)
	var models = make(map[string][]provider.Provider)

	for providerName, providerConf := range conf.Providers {
		p, err := factory.NewProvider(providerName, providerConf)
		if err != nil {
			return models, err
		}
		p = instrument.NewInstrumentedProvider(p, metrics)
		providers[providerName] = p
	}
	for modelName, providerNames := range conf.Routes {
		for _, providerName := range providerNames {
			p, ok := providers[providerName]
			if !ok {
				return models, fmt.Errorf("routes.%s: unknown provider %q", modelName, providerName)
			}
			models[modelName] = append(models[modelName], p)
		}
	}
	return models, nil
}

func buildClientLimits(conf config.Config) map[string]ratelimit.Limit {
	clientLimits := make(map[string]ratelimit.Limit)
	for _, ck := range conf.ClientKeys {
		if ck.RateLimit != nil {
			clientLimits[ck.Name] = ratelimit.Limit{
				PerSecond: float64(ck.RateLimit.RequestsPerMinute) / 60,
				Burst:     float64(ck.RateLimit.Burst),
			}
		}
	}
	return clientLimits
}

func buildClientKeys(conf config.Config) map[string]string {
	clientKeys := make(map[string]string)

	for _, clientKey := range conf.ClientKeys {
		clientKeys[clientKey.KeyHash] = clientKey.Name
	}
	return clientKeys
}

func buildPrices(conf config.Config) usage.Prices {
	prices := make(usage.Prices)
	for providerName, providerConf := range conf.Providers {
		for modelName, price := range providerConf.Prices {
			if _, ok := prices[providerName]; !ok {
				prices[providerName] = make(map[string]usage.Price)
			}
			prices[providerName][modelName] = usage.Price{
				Input:  price.Input,
				Output: price.Output,
			}
		}
	}

	return prices
}

func setupMetrics() (*prometheus.Registry, *metric.Metrics) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	// register custom metric
	customMetrics := metric.New(reg)

	return reg, customMetrics
}

func setupRedisClient(conf config.Config, logger *slog.Logger) (client *redis.Client) {
	if conf.Cache == nil {
		logger.Info("no redis configuration found, continuing without redis.")
		return client
	}

	opts, err := redis.ParseURL(conf.Cache.RedisURL)
	if err != nil {
		logger.Warn("error occurred while parsing redis URL", "error", err.Error())
		return nil
	}
	client = redis.NewClient(opts)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	cmd := client.Ping(ctx)
	cancel()
	_, err = cmd.Result()
	if err != nil {
		_ = client.Close()
		client = nil
		logger.Warn("error occurred while PING redis instance", "error", err.Error())
	}

	return
}

func setupRedisCache(conf config.Config, redisClient *redis.Client, logger *slog.Logger) *cache.Redis {
	var redisCache *cache.Redis
	if redisClient != nil {
		redisCache = cache.NewRedis(redisClient)
		logger.Info("redis configuration found, continuing with a redis cache.")
	} else {
		logger.Info("no redis configuration found, continuing without a redis cache.")
	}
	return redisCache
}

func setupUsageStore(conf config.Config, logger *slog.Logger) *usage.Postgres {
	var usageStore *usage.Postgres
	if conf.Usage != nil {
		var err error
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		if usageStore, err = usage.NewPostgres(ctx, conf.Usage.PostgresURL); err != nil {
			if usageStore != nil {
				usageStore.Close()
			}
			usageStore = nil
			logger.Warn("error occurred while connecting to postgreSQL, continuing without a usage store : ", "error", err.Error())
		}
		cancel()
	} else {
		logger.Info("no usage configuration found, continuing without a usage store")
	}
	return usageStore
}

func setupRateLimiter(conf config.Config, redisClient *redis.Client, logger *slog.Logger) ratelimit.RateLimiter {
	clientLimits := buildClientLimits(conf)
	var limiter ratelimit.RateLimiter
	if len(clientLimits) > 0 {
		if redisClient != nil {
			limiter = ratelimit.NewRedisLimiter(redisClient, clientLimits, logger)
			logger.Info("redis configuration found, continuing with a redis rate limiter.")
		} else {
			limiter = ratelimit.NewInMemoryLimiter(clientLimits)
			logger.Info("no redis configuration found, continuing with a in-memory rate limiter.")
		}
	}

	return limiter
}
