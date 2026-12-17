package config_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"example.com/courseproject/internal/config"
)

func testValues() map[string]string {
	return map[string]string{
		"SHOP_HTTP_ADDR": ":8080", "PROVIDER_HTTP_ADDR": ":8080", "POSTGRES_HOST": "postgres", "POSTGRES_PORT": "5432",
		"SHOP_DB_NAME": "shop", "SHOP_DB_USER": "shop", "SHOP_DB_PASSWORD": "test-only☀@/?:",
		"PROVIDER_DB_NAME": "provider", "PROVIDER_DB_USER": "provider", "PROVIDER_DB_PASSWORD": "test-only-other",
		"WEBHOOK_HMAC_KEY_HEX": strings.Repeat("bc", 32), "PROVIDER_BASE_URL": "http://provider:8080",
		"SHOP_WEBHOOK_URL": "http://shop:8080/v1/webhooks/payments", "OUTBOUND_HTTP_TIMEOUT": "3s", "LOG_LEVEL": "info",
		"SHOP_ORDERS_TOKEN": "test-orders", "SHOP_AUDIT_TOKEN": "test-audit", "PROVIDER_OPERATOR_TOKEN": "test-operator",
		"PROVIDER_REGISTRATION_TOKEN": "test-registration",
	}
}

func TestServiceConfiguration(t *testing.T) {
	values := testValues()
	for _, role := range []string{"shop", "provider"} {
		cfg, err := config.Load(role, func(k string) string { return values[k] })
		if err != nil {
			t.Fatal(err)
		}
		loc, err := url.Parse(cfg.DatabaseURL)
		if err != nil {
			t.Fatal(err)
		}
		pass, _ := loc.User.Password()
		if loc.Query().Get("sslmode") != "disable" || loc.Path != "/"+role || loc.User.Username() != role || pass != values[strings.ToUpper(role)+"_DB_PASSWORD"] ||
			cfg.Timeout != 3*time.Second || len(cfg.Key) != 32 {
			t.Fatal("unexpected database or service configuration")
		}
	}
}

func TestRejectsInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct{ k, v string }{
		{"SHOP_ORDERS_TOKEN", ""}, {"WEBHOOK_HMAC_KEY_HEX", "bad-hex"}, {"PROVIDER_BASE_URL", "file:///tmp/file"},
		{"PROVIDER_BASE_URL", "http://x%z"}, {"OUTBOUND_HTTP_TIMEOUT", "-2s"}, {"LOG_LEVEL", "wrong"},
		{"POSTGRES_PORT", "not-a-port"}, {"SHOP_AUDIT_TOKEN", "test-orders"},
	} {
		t.Run(tc.k+tc.v, func(t *testing.T) {
			values := testValues()
			values[tc.k] = tc.v
			if _, err := config.Load("shop", func(k string) string { return values[k] }); err == nil {
				t.Fatal("expected configuration error")
			}
		})
	}
	if _, err := config.Load("unknown", func(string) string { return "" }); err == nil {
		t.Fatal("accepted unknown service")
	}
}

func TestDatabaseTLS(t *testing.T) {
	values := testValues()
	values["POSTGRES_SSLMODE"] = "verify-full"
	values["POSTGRES_SSLROOTCERT"] = "/opt/course/cloud-ca.pem"
	cfg, err := config.Load("shop", func(key string) string { return values[key] })
	if err != nil {
		t.Fatal(err)
	}
	db, err := url.Parse(cfg.DatabaseURL)
	if err != nil || db.Query().Get("sslmode") != "verify-full" || db.Query().Get("sslrootcert") != values["POSTGRES_SSLROOTCERT"] {
		t.Fatal("database connection must verify the server certificate and hostname")
	}
	for _, mode := range []string{"verify-full", "require"} {
		values["POSTGRES_SSLMODE"] = mode
		delete(values, "POSTGRES_SSLROOTCERT")
		if _, err := config.Load("shop", func(key string) string { return values[key] }); err == nil {
			t.Fatalf("accepted incomplete or unsupported TLS configuration: %s", mode)
		}
	}
}
