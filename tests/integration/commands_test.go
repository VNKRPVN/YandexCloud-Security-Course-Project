package integration_test

import (
	"fmt"
	"net/http"
	"testing"

	providerdomain "example.com/courseproject/internal/provider/domain"
	"example.com/courseproject/internal/webhook"
	"github.com/google/uuid"
)

func TestProviderReadAndIdempotentRegistration(t *testing.T) {
	f := newFixture(t)
	order := f.createOrder(t)
	id := f.startPayment(t, order.ID)
	route := "/v1/demo/payments/" + id
	status, raw := call(t, f.provider.URL+route, http.MethodGet, f.operatorToken, "", "")
	wantStatus(t, status, 200, raw)
	if result := decode[providerdomain.Payment](t, raw); result.Status != "PENDING" || result.EventID != nil {
		t.Fatalf("pending provider state = %+v", result)
	}
	uri := f.provider.URL + "/v1/payments"
	payload := func(paymentID string, amount int) string {
		return fmt.Sprintf(`{"payment_id":"%s","order_id":"%s","amount_rub":%d}`, paymentID, order.ID, amount)
	}
	status, raw = call(t, uri, http.MethodPost, f.registrationToken, "", payload(id, 5000))
	wantStatus(t, status, 200, raw)
	if got := decode[webhook.PaymentID](t, raw).ID; got != id {
		t.Fatal("registration returned another ID")
	}
	for _, body := range []string{payload(id, 6000), payload(uuid.NewString(), 5000)} {
		status, raw = call(t, uri, http.MethodPost, f.registrationToken, "", body)
		wantStatus(t, status, 409, raw)
	}
	payment := f.confirm(t, id)
	status, raw = call(t, f.provider.URL+route, http.MethodGet, f.operatorToken, "", "")
	wantStatus(t, status, 200, raw)
	if got := decode[providerdomain.Payment](t, raw); got.Status != "SUCCEEDED" || got.EventID == nil || *got.EventID != *payment.EventID {
		t.Fatalf("confirmed provider state = %+v", got)
	}
}

func TestCommandRejections(t *testing.T) {
	f := newFixture(t)
	shop := f.shop.URL
	provider := f.provider.URL
	missing := uuid.NewString()
	for _, tc := range []struct {
		base, path, method, token, key, body string
		status                               int
	}{
		{shop, "/v1/orders", http.MethodPost, f.ordersToken, "", `{"amount_rub":5000}`, 400},
		{shop, "/v1/orders", http.MethodPost, f.ordersToken, uuid.NewString(), `{"amount_rub":0}`, 400},
		{shop, "/v1/orders", http.MethodPost, f.auditToken, uuid.NewString(), `{"amount_rub":5}`, 403},
		{shop, "/v1/orders/" + missing, http.MethodGet, f.ordersToken, "", "", 404},
		{shop, "/v1/orders/wrong", http.MethodGet, f.ordersToken, "", "", 400},
		{shop, "/v1/orders/" + missing + "/payments", http.MethodPost, f.ordersToken, "", "", 404},
		{shop, "/v1/orders/" + missing + "/payments", http.MethodPost, f.ordersToken, "", "{}", 400},
		{provider, "/v1/payments", http.MethodPost, f.registrationToken, "", "{}", 400},
		{provider, "/v1/payments", http.MethodPost, f.registrationToken, "", "", 415},
		{provider, "/v1/demo/payments/wrong", http.MethodGet, f.operatorToken, "", "", 400},
		{provider, "/v1/demo/payments/" + missing, http.MethodGet, f.operatorToken, "", "", 404},
		{provider, "/v1/demo/payments/" + missing + "/confirm", http.MethodPost, f.operatorToken, "", "", 404},
		{provider, "/v1/demo/payments/" + missing + "/confirm", http.MethodPost, f.operatorToken, "", "{}", 400},
		{provider, "/v1/demo/payments/" + missing + "/deliver", http.MethodPost, f.operatorToken, "", "", 404},
		{provider, "/v1/demo/payments/" + missing + "/deliver", http.MethodPost, f.operatorToken, "", "{}", 400},
		{shop, "/v1/webhooks/payments", http.MethodPost, "", "", "", 415},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			status, body := call(t, tc.base+tc.path, tc.method, tc.token, tc.key, tc.body)
			wantStatus(t, status, tc.status, body)
		})
	}
}
