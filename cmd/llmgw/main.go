package main

import (
	"context"
	"errors"
	"fmt"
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

func run() error {
	conf, err := config.Load(os.Getenv("CONFIG_PATH"))
	if err != nil {
		return err
	}

	modelProviders, err := buildModelProviders(conf)

	if err != nil {
		return err
	}

	addr := fmt.Sprintf("%s:%d", conf.Server.Host, conf.Server.Port)
	httpserver := server.New(
		server.WithAddr(addr),
		server.WithReadHeaderTimeout(conf.Server.ReadHeaderTimeout),
		server.WithModelProviders(modelProviders),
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
