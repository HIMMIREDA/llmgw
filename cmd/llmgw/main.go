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
	"github.com/HIMMIREDA/llmgw/internal/ratelimit"
	"github.com/HIMMIREDA/llmgw/internal/server"
	"github.com/HIMMIREDA/llmgw/internal/usage/recorder"
)

func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	conf, err := config.Load(os.Getenv("CONFIG_PATH"))
	if err != nil {
		return err
	}

	metricsRegistry, metrics := setupMetrics()

	var redisCache cache.Cache
	if rc := setupRedisCache(conf, logger); rc != nil {
		redisCache = cache.NewInstrumentedCache(rc, metrics)
		defer rc.Close()
	}

	numOfWorkers := 10
	bufferSize := 10000
	usageStore := setupUsageStore(conf, logger)
	var usageRecorder recorder.Recorder
	if usageStore != nil {
		rec := recorder.NewAsyncRecorder(usageStore, logger, bufferSize, numOfWorkers)
		usageRecorder = rec
		defer usageStore.Close()
		defer rec.Close()
	}

	modelProviders, err := buildModelProviders(conf, metrics)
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

	if limiter != nil {
		limiter = ratelimit.NewInstrumentedRateLimiter(limiter, metrics)
	}

	if redisCache != nil {
		redisCache = cache.NewInstrumentedCache(redisCache, metrics)
	}

	opts := []server.OptionFunc{
		server.WithAddr(addr),
		server.WithReadHeaderTimeout(conf.Server.ReadHeaderTimeout),
		server.WithModelProviders(modelProviders),
		server.WithLogger(logger),
		server.WithClientKeys(clientKeys),
		server.WithRateLimiter(limiter),
		server.WithPrices(modelPrices),
		server.WithMetrics(metricsRegistry, metrics),
	}
	if redisCache != nil {
		opts = append(opts, server.WithCache(redisCache, conf.Cache.TTL))
	}
	if usageStore != nil {
		opts = append(opts, server.WithUsageStore(usageStore))
	}

	if usageRecorder != nil {
		opts = append(opts, server.WithUsageRecorder(recorder.NewInstrumentedRecorder(usageRecorder, metrics)))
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
