package runtimeapp_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"

	"example.com/courseproject/internal/runtimeapp"
)

func TestServerShutdownAndBindFailure(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := runtimeapp.Serve(ctx, "127.0.0.1:0", http.NewServeMux(), logger); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	if err := runtimeapp.Serve(t.Context(), listener.Addr().String(), http.NewServeMux(), logger); err == nil {
		t.Fatal("expected bind error")
	}
}

func TestPoolConfiguration(t *testing.T) {
	pool, err := runtimeapp.Open(t.Context(), "postgres://example:example@localhost:5432/example?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	pool.Close()
	if _, err := runtimeapp.Open(t.Context(), "postgres://%"); err == nil {
		t.Fatal("accepted malformed connection configuration")
	}
}
