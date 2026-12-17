package demotrace_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/courseproject/internal/demotrace"
	"github.com/google/uuid"
)

func TestExchangeRequiresReaderAndDoesNotReturnOtherHeaders(t *testing.T) {
	const input = `{"event_id":"11111111-1111-4111-8111-111111111111","order_id":"22222222-2222-4222-8222-222222222222","payment_id":"33333333-3333-4333-8333-333333333333","type":"payment.succeeded","amount_rub":5000}`
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		message := demotrace.Webhook([]byte(input), r.Header.Values("X-Webhook-Timestamp"))
		demotrace.Record(r.Context(), demotrace.Exchange{Path: r.URL.Path, Request: message, RequestHeaders: demotrace.Headers(r.Header)})
		w.WriteHeader(http.StatusNoContent)
	})
	handler := demotrace.Wrap(next, "test-audit", "test-order", false)
	id := uuid.NewString()
	post := httptest.NewRequest(http.MethodPost, "/v1/webhooks/payments", nil)
	post.Header.Set(demotrace.Header, id)
	post.Header.Set("X-Webhook-Timestamp", "1796896800")
	post.Header.Set("X-Webhook-Signature", "signature-private-fixture")
	post.Header.Set("X-Unlisted", "unknown-sensitive-header")
	handler.ServeHTTP(httptest.NewRecorder(), post)
	for _, tc := range []struct {
		token, id string
		status    int
	}{
		{"", id, 401},
		{"test-order", id, 403},
		{"test-audit", uuid.NewString(), 404},
		{"test-audit", id, 200},
	} {
		request := httptest.NewRequest(http.MethodGet, demotrace.Route+tc.id, nil)
		if tc.token != "" {
			request.Header.Set("Authorization", "Bearer "+tc.token)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != tc.status {
			t.Fatalf("role response: got %d want %d", response.Code, tc.status)
		}
		if response.Code == 200 {
			found := response.Body.String()
			if strings.Contains(found, "signature-private-fixture") || strings.Contains(found, "test-audit") || strings.Contains(found, "unknown-sensitive-header") || !strings.Contains(found, `"X-Webhook-Signature":"[скрыто]"`) || !strings.Contains(found, `"amount_rub":5000`) || !strings.Contains(found, `"timestamp":1796896800`) {
				t.Fatal("unexpected diagnostic projection")
			}
		}
	}
}
