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
	"github.com/HIMMIREDA/llmgw/internal/server"
)

func run() error {
	conf, err := config.Load(os.Getenv("CONFIG_PATH"))
	if err != nil {
		return err
	}

	addr := fmt.Sprintf("%s:%d", conf.Server.Host, conf.Server.Port)
	httpserver := server.New(
		server.WithAddr(addr),
		server.WithReadHeaderTimeout(conf.Server.ReadHeaderTimeout),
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
