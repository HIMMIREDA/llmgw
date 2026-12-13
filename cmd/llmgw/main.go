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

	config "github.com/HIMMIREDA/llmgw/internal/config"
	"github.com/HIMMIREDA/llmgw/internal/provider"
	"github.com/HIMMIREDA/llmgw/internal/provider/factory"
	"github.com/HIMMIREDA/llmgw/internal/server"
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

func buildClientKeys(conf config.Config) map[string]string {
	clientKeys := make(map[string]string)

	for _, clientKey := range conf.ClientKeys {
		clientKeys[clientKey.KeyHash] = clientKey.Name
	}
	return clientKeys
}

func run() error {
	conf, err := config.Load(os.Getenv("CONFIG_PATH"))
	if err != nil {
		return err
	}

	modelProviders, err := buildModelProviders(conf)

	if err != nil {
		return err
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	clientKeys := buildClientKeys(conf)
	if len(clientKeys) == 0 {
		logger.Warn("no clientKeys configured: every /v1 request will get 401")
	}

	addr := fmt.Sprintf("%s:%d", conf.Server.Host, conf.Server.Port)
	httpserver := server.New(
		server.WithAddr(addr),
		server.WithReadHeaderTimeout(conf.Server.ReadHeaderTimeout),
		server.WithModelProviders(modelProviders),
		server.WithLogger(logger),
		server.WithClientKeys(clientKeys),
	)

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
