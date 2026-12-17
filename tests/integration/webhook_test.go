package integration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"testing"

	providerdomain "example.com/courseproject/internal/provider/domain"
	shopdomain "example.com/courseproject/internal/shop/domain"
	"example.com/courseproject/internal/webhook"
	"github.com/google/uuid"
)

type problem struct {
	Code      string `json:"error"`
	RequestID string `json:"request_id"`
}

func (f *fixture) notice(t *testing.T) (shopdomain.Order, webhook.Event) {
	t.Helper()
	order := f.createOrder(t)
	payment := f.startPayment(t, order.ID)
	event := f.confirm(t, payment)
	return order, webhook.Event{ID: *event.EventID, Type: webhook.Succeeded, OrderID: order.ID, PaymentID: payment, Amount: order.Amount}
}

func (f *fixture) audit(t *testing.T, requestID string) shopdomain.Audit {
	t.Helper()
	status, body := call(t, f.shop.URL+"/v1/admin/webhook-audit?limit=100", http.MethodGet, f.auditToken, "", "")
	wantStatus(t, status, 200, body)
	for _, item := range decode[struct{ Items []shopdomain.Audit }](t, body).Items {
		if item.RequestID == requestID {
			return item
		}
	}
	t.Fatal("audit entry not found for", requestID)
	return shopdomain.Audit{}
}

func encode(t *testing.T, event webhook.Event) []byte {
	t.Helper()
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func (f *fixture) submit(t *testing.T, stamp, signature string, body []byte) (int, []byte) {
	t.Helper()
	return f.submitWithType(t, stamp, signature, "application/json", body)
}

func (f *fixture) submitWithType(t *testing.T, stamp, signature, mediaType string, body []byte) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.shop.URL+"/v1/webhooks/payments", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mediaType)
	if stamp != "" {
		req.Header.Set("X-Webhook-Timestamp", stamp)
	}
	if signature != "" {
		req.Header.Set("X-Webhook-Signature", signature)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, raw
}

func TestWebhookRejectionsAreAudited(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct {
		name     string
		status   int
		reason   string
		verified bool
	}{
		{"missing timestamp", 401, "invalid_timestamp_header", false},
		{"unsupported media type", 415, "unsupported_media_type", false},
		{"payload too large", 413, "payload_too_large", false},
		{"missing signature", 401, "invalid_signature", false},
		{"different signature", 401, "invalid_signature", false},
		{"changed signed body", 401, "invalid_signature", false},
		{"expired authentic first delivery", 422, "expired", false},
		{"future authenticated timestamp", 422, "timestamp_in_future", false},
		{"unknown event type", 422, "unsupported_event_type", true},
		{"amount differs", 422, "amount_mismatch", true},
		{"unknown order", 422, "unknown_order", true},
		{"unknown payment", 422, "unknown_payment", true},
		{"payment belongs to another order", 422, "payment_order_mismatch", true},
		{"duplicate JSON key", 400, "invalid_request", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			order, event := f.notice(t)
			body := encode(t, event)
			stamp := strconv.FormatInt(f.now.Load(), 10)
			signingKey := f.key
			var sentBody []byte
			mediaType := "application/json"
			switch tc.name {
			case "missing timestamp":
				stamp = ""
			case "unsupported media type":
				mediaType = "text/plain"
			case "payload too large":
				sentBody = bytes.Repeat([]byte(" "), 16*1024+1)
			case "different signature":
				signingKey = []byte("isolated test fixture")
			case "changed signed body":
				event.Amount++
				sentBody = encode(t, event)
			case "expired authentic first delivery":
				stamp = strconv.FormatInt(f.now.Load()-21, 10)
			case "future authenticated timestamp":
				stamp = strconv.FormatInt(f.now.Load()+1, 10)
			case "unknown event type":
				event.Type = "test.other"
				body = encode(t, event)
			case "amount differs":
				event.Amount++
				body = encode(t, event)
			case "unknown order":
				event.OrderID = uuid.NewString()
				body = encode(t, event)
			case "unknown payment":
				event.PaymentID = uuid.NewString()
				body = encode(t, event)
			case "payment belongs to another order":
				event.OrderID = f.createOrder(t).ID
				body = encode(t, event)
			case "duplicate JSON key":
				body = append(append([]byte{}, body[:len(body)-1]...), []byte(`,"amount_rub":5000}`)...)
			}
			signature := webhook.Sign(signingKey, stamp, body)
			if tc.name == "missing signature" {
				signature = ""
			}
			if sentBody == nil {
				sentBody = body
			}
			status, raw := f.submitWithType(t, stamp, signature, mediaType, sentBody)
			wantStatus(t, status, tc.status, raw)
			audit := f.audit(t, decode[problem](t, raw).RequestID)
			if audit.Outcome != "rejected" || audit.Reason != tc.reason || (audit.EventID != nil) != tc.verified {
				t.Fatalf("unexpected audit outcome: %+v", audit)
			}
			if f.order(t, order.ID).Status != "PENDING" {
				t.Fatal("rejected message changed the order")
			}
		})
	}
}

func TestProcessedEventConflictsAndAuditAccess(t *testing.T) {
	f := newFixture(t)
	order, event := f.notice(t)
	first := f.deliver(t, event.PaymentID)
	if first.RequestID == nil || first.Outcome != "processed" {
		t.Fatalf("first delivery = %+v", first)
	}
	if audit := f.audit(t, *first.RequestID); audit.Reason != "accepted" || audit.EventID == nil || *audit.EventID != event.ID {
		t.Fatalf("processed audit = %+v", audit)
	}
	for _, tc := range []struct {
		newID  bool
		reason string
	}{
		{false, "event_id_conflict"}, {true, "payment_already_processed"},
	} {
		changed := event
		if tc.newID {
			changed.ID = uuid.NewString()
		} else {
			changed.Amount++
		}
		body := encode(t, changed)
		stamp := strconv.FormatInt(f.now.Load(), 10)
		status, raw := f.submit(t, stamp, webhook.Sign(f.key, stamp, body), body)
		wantStatus(t, status, 409, raw)
		if audit := f.audit(t, decode[problem](t, raw).RequestID); audit.Reason != tc.reason {
			t.Fatalf("audit reason = %s, want %s", audit.Reason, tc.reason)
		}
	}
	if f.order(t, order.ID).Status != "PAID" {
		t.Fatal("conflict changed the order")
	}
	f.now.Add(21)
	if got := f.deliver(t, event.PaymentID); got.Outcome != "rejected" || got.HTTPStatus == nil || *got.HTTPStatus != 422 {
		t.Fatalf("replay outside window = %+v", got)
	}
	for token, want := range map[string]int{"": 401, f.ordersToken: 403, f.auditToken: 200} {
		status, body := call(t, f.shop.URL+"/v1/admin/webhook-audit", http.MethodGet, token, "", "")
		wantStatus(t, status, want, body)
	}
	status, body := call(t, f.shop.URL+"/v1/admin/webhook-audit?limit=101", http.MethodGet, f.auditToken, "", "")
	wantStatus(t, status, 400, body)
}

func TestConcurrentDeliveryChangesOrderOnce(t *testing.T) {
	f := newFixture(t)
	order, event := f.notice(t)
	out := make(chan string, 2)
	for range 2 {
		go func() {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost,
				f.provider.URL+"/v1/demo/payments/"+event.PaymentID+"/deliver", nil)
			if err != nil {
				out <- err.Error()
				return
			}
			req.Header.Set("Authorization", "Bearer "+f.operatorToken)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				out <- err.Error()
				return
			}
			defer func() { _ = res.Body.Close() }()
			var result providerdomain.DeliveryResult
			if err := json.NewDecoder(res.Body).Decode(&result); err != nil {
				out <- err.Error()
				return
			}
			if res.StatusCode != 200 {
				out <- fmt.Sprintf("HTTP %d", res.StatusCode)
				return
			}
			out <- result.Delivery.Outcome
		}()
	}
	counts := map[string]int{}
	for range 2 {
		counts[<-out]++
	}
	if counts["processed"] != 1 || counts["duplicate"] != 1 {
		t.Fatalf("outcomes = %v", counts)
	}
	if f.order(t, order.ID).Status != "PAID" {
		t.Fatal("order is not paid")
	}
}
