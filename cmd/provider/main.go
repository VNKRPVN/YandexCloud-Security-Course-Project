package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/courseproject/internal/config"
	"example.com/courseproject/internal/demotrace"
	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/provider/httpapi"
	"example.com/courseproject/internal/provider/postgres"
	"example.com/courseproject/internal/provider/usecase"
	"example.com/courseproject/internal/provider/webhookclient"
	"example.com/courseproject/internal/runtimeapp"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
		logger.Error("provider_stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.Load("provider", os.Getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	pool, err := runtimeapp.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return errors.New("invalid provider database configuration")
	}
	defer pool.Close()
	sender := webhookclient.New(cfg.PeerURL, cfg.Key, httpx.Client(cfg.Timeout))
	service := usecase.New(postgres.New(pool), sender, time.Now)
	var handler http.Handler = httpapi.New(service, pool.Ping, cfg.OperatorToken, cfg.RegistrationToken, logger)
	if os.Getenv("DEMO_TRACE_ENABLED") == "1" {
		handler = demotrace.Wrap(handler, cfg.OperatorToken, cfg.RegistrationToken, false)
	}
	return runtimeapp.Serve(ctx, cfg.Addr, handler, logger)
}
