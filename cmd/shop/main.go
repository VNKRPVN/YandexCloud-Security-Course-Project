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
	"example.com/courseproject/internal/runtimeapp"
	"example.com/courseproject/internal/shop/httpapi"
	"example.com/courseproject/internal/shop/postgres"
	"example.com/courseproject/internal/shop/providerclient"
	"example.com/courseproject/internal/shop/usecase"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
		logger.Error("shop_stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	cfg, err := config.Load("shop", os.Getenv)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	pool, err := runtimeapp.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return errors.New("invalid shop database configuration")
	}
	defer pool.Close()
	client := providerclient.New(cfg.PeerURL, cfg.RegistrationToken, httpx.Client(cfg.Timeout))
	service := usecase.New(postgres.New(pool), client, cfg.Key, time.Now)
	var handler http.Handler = httpapi.New(service, pool.Ping, cfg.OperatorToken, cfg.SecondaryToken, logger)
	if os.Getenv("DEMO_TRACE_ENABLED") == "1" {
		handler = demotrace.Wrap(handler, cfg.SecondaryToken, cfg.OperatorToken, os.Getenv("DEMO_SHOW_HMAC_TAGS") == "1")
	}
	return runtimeapp.Serve(ctx, cfg.Addr, handler, logger)
}
