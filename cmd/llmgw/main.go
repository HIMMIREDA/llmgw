package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/HIMMIREDA/llmgw/internal/cache"
	"github.com/HIMMIREDA/llmgw/internal/config"
	"github.com/HIMMIREDA/llmgw/internal/metrics"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/provider/factory"
	"github.com/HIMMIREDA/llmgw/internal/ratelimit"
	"github.com/HIMMIREDA/llmgw/internal/server"
	"github.com/HIMMIREDA/llmgw/internal/usage"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

func buildModelProviders(conf config.Config) (map[string][]provider.Provider, error) {
	var providers = make(map[string]provider.Provider)
	var models = make(map[string][]provider.Provider)

	for providerName, providerConf := range conf.Providers {
		p, err := factory.NewProvider(providerName, providerConf)
		if err != nil {
			return models, err
		}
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

func setupMetrics() (*prometheus.Registry, *metrics.Metrics) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	// register custom metrics
	customMetrics := metrics.New(reg)

	return reg, customMetrics
}

func setupCache(conf config.Config, logger *slog.Logger) *cache.Redis {
	var redisCache *cache.Redis
	if conf.Cache != nil {
		var err error
		if redisCache, err = cache.NewRedis(conf.Cache.RedisURL); err != nil {
			redisCache = nil
			logger.Warn("error occurred while connecting to redis instance, continuing without a cache : ", "error", err.Error())
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			if err = redisCache.Ping(ctx); err != nil {
				_ = redisCache.Close()
				redisCache = nil
				logger.Warn("error occurred while PING redis instance", "error", err.Error())
			}
			cancel()
		}
	} else {
		logger.Info("no redis configuration found, continuing without a cache")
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

func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	conf, err := config.Load(os.Getenv("CONFIG_PATH"))
	if err != nil {
		return err
	}

	metricsRegistry, customMetrics := setupMetrics()

	redisCache := setupCache(conf, logger)
	if redisCache != nil {
		defer redisCache.Close()
	}

	numOfWorkers := 10
	bufferSize := 10000
	usageStore := setupUsageStore(conf, logger)
	var usageRecorder *usage.Recorder
	if usageStore != nil {
		usageRecorder = usage.NewRecorder(usageStore, customMetrics, logger, bufferSize, numOfWorkers)
		defer usageStore.Close()
		defer usageRecorder.Close()
	}

	modelProviders, err := buildModelProviders(conf)
	if err != nil {
		return err
	}

	clientKeys := buildClientKeys(conf)
	if len(clientKeys) == 0 {
		logger.Warn("no clientKeys configured: every /v1 request will get 401")
	}

	clientLimits := buildClientLimits(conf)
	var limiter ratelimit.RateLimiter
	if len(clientLimits) > 0 {
		limiter = ratelimit.New(clientLimits)
	}

	modelPrices := buildPrices(conf)

	addr := fmt.Sprintf("%s:%d", conf.Server.Host, conf.Server.Port)

	opts := []server.OptionFunc{
		server.WithAddr(addr),
		server.WithReadHeaderTimeout(conf.Server.ReadHeaderTimeout),
		server.WithModelProviders(modelProviders),
		server.WithLogger(logger),
		server.WithClientKeys(clientKeys),
		server.WithRateLimiter(limiter),
		server.WithPrices(modelPrices),
		server.WithMetrics(metricsRegistry, customMetrics),
	}
	if redisCache != nil {
		opts = append(opts, server.WithCache(redisCache, conf.Cache.TTL))
	}
	if usageStore != nil {
		opts = append(opts, server.WithUsageStore(usageStore))
		opts = append(opts, server.WithUsageRecorder(usageRecorder))
	}

	httpserver := server.New(opts...)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() {
		fmt.Printf("Listening on %s\n", addr)
		err := httpserver.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			return
		}
		if err != nil {
			errCh <- err
		}
	}()

	select {
	case err = <-errCh:
		if err != nil {
			return err
		}
	case <-ctx.Done():
		fmt.Println("Shutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second*30)
		defer cancel()
		err = httpserver.Shutdown(shutdownCtx)
		if err != nil {
			return err
		}
		fmt.Printf("server has shut down successfully.\n")
	}

	return nil
}

func main() {
	err := run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s\n", err)
		os.Exit(1)
	}
}
