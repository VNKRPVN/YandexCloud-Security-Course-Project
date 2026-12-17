package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"example.com/courseproject/internal/config"
	"example.com/courseproject/internal/shop/domain"
	"example.com/courseproject/internal/shop/httpapi"
	"example.com/courseproject/internal/shop/postgres"
	"example.com/courseproject/internal/shop/usecase"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func testConfig(t *testing.T, role string) config.Config {
	t.Helper()
	if os.Getenv("COURSE_INTEGRATION") != "1" {
		t.Skip("set COURSE_INTEGRATION=1 with the test PostgreSQL container running")
	}
	raw, err := os.ReadFile("../../.env")
	if err != nil {
		t.Fatal("read local integration environment:", err)
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if ok {
			values[key] = value
		}
	}
	values["POSTGRES_HOST"] = "127.0.0.1"
	values["POSTGRES_PORT"] = os.Getenv("TEST_POSTGRES_PORT")
	if values["POSTGRES_PORT"] == "" {
		values["POSTGRES_PORT"] = "15432"
	}
	cfg, err := config.Load(role, func(key string) string { return values[key] })
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func testPool(t *testing.T, databaseURL string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), databaseURL)
	if err != nil {
		t.Fatal("invalid integration DB configuration")
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatal("test PostgreSQL unavailable")
	}
	return pool
}

func call(t *testing.T, url, method, token, key, body string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, data
}

func wantStatus(t *testing.T, actual, want int, body []byte) {
	t.Helper()
	if actual != want {
		t.Fatalf("status = %d, want %d; response = %s", actual, want, body)
	}
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(body, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOrderCreationAndExplicitIdempotency(t *testing.T) {
	cfg := testConfig(t, "shop")
	pool := testPool(t, cfg.DatabaseURL)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	server := httptest.NewServer(httpapi.New(usecase.New(postgres.New(pool), nil, cfg.Key, time.Now),
		pool.Ping, cfg.OperatorToken, cfg.SecondaryToken, logger))
	t.Cleanup(server.Close)

	key := uuid.NewString()
	status, data := call(t, server.URL+"/v1/orders", http.MethodPost, cfg.OperatorToken, key, `{"amount_rub":5000}`)
	wantStatus(t, status, 201, data)
	created := decode[domain.Order](t, data)
	if created.Status != "PENDING" || created.Amount != 5000 || created.PaymentID != nil || created.PaidAt != nil {
		t.Fatalf("unexpected order: %+v", created)
	}
	status, data = call(t, server.URL+"/v1/orders", http.MethodPost, cfg.OperatorToken, key, `{"amount_rub":5000}`)
	wantStatus(t, status, 200, data)
	if again := decode[domain.Order](t, data); again.ID != created.ID {
		t.Fatal("created a second order")
	}
	status, data = call(t, server.URL+"/v1/orders", http.MethodPost, cfg.OperatorToken, key, `{"amount_rub":6000}`)
	wantStatus(t, status, 409, data)
	status, data = call(t, server.URL+"/v1/orders/"+created.ID, http.MethodGet, cfg.OperatorToken, "", "")
	wantStatus(t, status, 200, data)
	if got := decode[domain.Order](t, data); got.ID != created.ID {
		t.Fatal("returned a different order")
	}
}
