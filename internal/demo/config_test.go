package demo_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"example.com/courseproject/internal/demo"
)

func TestLocalDemoConfigReadsFileAndEnvironment(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile(".env", []byte("# fixture\nDEMO_PORT=8098\nYANDEX_FOLDER_ID=fixture-folder\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DEMO_PORT", "8099")
	values, err := demo.Load()
	if err != nil || values["YANDEX_FOLDER_ID"] != "fixture-folder" {
		t.Fatalf("values=%v, error=%v", values, err)
	}
	port, err := demo.Port(values, "DEMO_PORT", 8090)
	if err != nil || port != 8099 {
		t.Fatalf("port=%d, error=%v", port, err)
	}
	if _, err := demo.LocalClient(values); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"SHOP_HOST_PORT", "PROVIDER_HOST_PORT"} {
		if _, err := demo.LocalClient(map[string]string{name: "65536"}); err == nil {
			t.Fatalf("accepted invalid %s", name)
		}
	}
}

func TestLocalDemoConfigWithoutEnvFile(t *testing.T) {
	t.Chdir(t.TempDir())
	if _, err := demo.Load(); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"x", strings.Repeat("00", 31)} {
		if _, err := demo.DecodeKey(raw); err == nil {
			t.Fatal("accepted invalid key")
		}
	}
}

func TestDemoConnectsToConfiguredShopAddress(t *testing.T) {
	contacted := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		contacted <- struct{}{}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer server.Close()
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHOP_HOST", "localhost")
	t.Setenv("SHOP_AUDIT_TOKEN", "test-audit")
	t.Setenv("SHOP_HOST_PORT", endpoint.Port())
	t.Chdir(t.TempDir())
	values, err := demo.Load()
	if err != nil {
		t.Fatal(err)
	}
	client, err := demo.LocalClient(values)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = client.Rejections(t.Context())
	select {
	case <-contacted:
	default:
		t.Fatal("configured shop address was not contacted")
	}
	for _, name := range []string{"SHOP_HOST", "PROVIDER_HOST"} {
		if _, err := demo.LocalClient(map[string]string{name: "http://elsewhere"}); err == nil {
			t.Fatalf("accepted a URL for %s", name)
		}
	}
}

func TestDemoShowsOrderKeyWithExplicitOption(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"order_id":"11111111-1111-4111-8111-111111111111","amount_rub":5000,"status":"PENDING"}`))
	}))
	defer server.Close()
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("SHOP_HOST", endpoint.Hostname())
	t.Setenv("SHOP_HOST_PORT", endpoint.Port())
	t.Setenv("PROVIDER_HOST", "10.42.20.10")
	t.Setenv("SHOP_ORDERS_TOKEN", "test-orders")
	for _, option := range []string{"0", "1"} {
		t.Run(option, func(t *testing.T) {
			t.Setenv("DEMO_SHOW_ORDER_KEY", option)
			values, err := demo.Load()
			if err != nil {
				t.Fatal(err)
			}
			client, err := demo.LocalClient(values)
			if err != nil {
				t.Fatal(err)
			}
			state := demo.State{Amount: 5000}
			trace, err := client.Step(t.Context(), "create", "", &state)
			if err != nil {
				t.Fatal(err)
			}
			key := trace.RequestHeaders["Idempotency-Key"]
			if (option == "1" && len(key) != 36) || (option == "0" && key != "[скрыто]") ||
				trace.RequestHeaders["Authorization"] != "[скрыто]" {
				t.Fatal("unexpected visibility of order or authorization header")
			}
		})
	}
}
