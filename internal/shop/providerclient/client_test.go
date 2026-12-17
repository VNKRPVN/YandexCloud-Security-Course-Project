package providerclient_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/courseproject/internal/fault"
	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/shop/providerclient"
	"example.com/courseproject/internal/webhook"
)

func TestRegistrationHTTPOutcomes(t *testing.T) {
	const id = "22222222-2222-4222-8222-222222222222"
	input := webhook.PaymentRequest{PaymentID: id}
	for _, tc := range []struct {
		code    int
		body    string
		created bool
		failure error
	}{
		{201, `{"payment_id":"` + id + `"}`, true, nil},
		{200, `{"payment_id":"` + id + `"}`, false, nil},
		{201, `{"payment_id":"wrong"}`, false, fault.ErrProviderError},
		{200, `invalid JSON`, false, fault.ErrProviderError},
		{409, "", false, fault.ErrConflict},
		{429, "", false, fault.ErrProviderUnavailable},
		{408, "", false, fault.ErrProviderUnavailable},
		{401, "", false, fault.ErrProviderError},
		{502, "", false, fault.ErrProviderUnavailable},
		{307, "", false, fault.ErrProviderError},
	} {
		t.Run(fmt.Sprint(tc.code), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Location", "/redirect")
				w.WriteHeader(tc.code)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client := providerclient.New(server.URL, "test", httpx.Client(time.Second))
			created, err := client.Register(t.Context(), input)
			if created != tc.created || !errors.Is(err, tc.failure) {
				t.Fatalf("created = %v, error = %v", created, err)
			}
		})
	}
	t.Run("canceled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		client := providerclient.New("http://127.0.0.1:1", "test", httpx.Client(time.Second))
		if _, err := client.Register(ctx, input); !errors.Is(err, fault.ErrProviderUnavailable) {
			t.Fatalf("registration error = %v", err)
		}
	})
}
