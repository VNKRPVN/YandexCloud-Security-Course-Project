package integration_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"

	"github.com/google/uuid"
	"testing"

	"example.com/courseproject/frontend"
	"example.com/courseproject/internal/demo"
	"example.com/courseproject/internal/demotrace"
)

func TestDemoWebRunsCourseScenarios(t *testing.T) {
	f := newFixture(t)
	client := demo.New(f.shop.URL, f.provider.URL, map[string]string{
		"SHOP_ORDERS_TOKEN":       f.ordersToken,
		"DEMO_TRACE_ENABLED":      "1",
		"SHOP_AUDIT_TOKEN":        f.auditToken,
		"PROVIDER_OPERATOR_TOKEN": f.operatorToken,
		"WEBHOOK_HMAC_KEY_HEX":    hex.EncodeToString(f.key),
	}, f.shop.Client())
	router := demo.Web(client, &demo.Analyzer{Read: client.Rejections}, frontend.Pages)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	for _, tc := range []struct {
		id, status, reason string
		code               int
	}{
		{"happy", "PAID", "accepted", 200},
		{"repeat", "PAID", "duplicate", 200},
		{"forged", "PENDING", "invalid_signature", 401},
		{"modified", "PENDING", "invalid_signature", 401},
		{"expired", "PENDING", "expired", 422},
	} {
		t.Run(tc.id, func(t *testing.T) {
			status, raw := call(t, server.URL+"/api/run", http.MethodPost, "", "", `{"scenario":"`+tc.id+`"}`)
			wantStatus(t, status, 200, raw)
			out := decode[demoReport](t, raw)
			if out.State.OrderStatus != tc.status || len(out.Traces) < 2 || (out.State.PaidAt != nil) != (tc.status == "PAID") {
				t.Fatalf("unexpected state: %+v", out.State)
			}
			var delivered []demo.Trace
			var confirmed, registration bool
			for _, trace := range out.Traces {
				switch trace.Action {
				case "register":
					registration = trace.Exchange != nil && trace.Exchange.Path == "/v1/payments" && trace.Exchange.Status == 201 &&
						trace.Exchange.Request != nil && trace.Exchange.RequestID != trace.RequestID
				case "confirm":
					confirmed = trace.Exchange != nil && trace.Exchange.Request != nil &&
						trace.Exchange.Request.Timestamp != nil && len(trace.Exchange.Request.Body) > 0
				case "deliver", "fixture":
					delivered = append(delivered, trace)
				}
			}
			wantDeliveries := 1
			if tc.id == "repeat" {
				wantDeliveries = 2
			}
			if !registration || !confirmed || len(delivered) != wantDeliveries {
				t.Fatalf("registration=%v confirmation=%v deliveries=%d", registration, confirmed, len(delivered))
			}
			last := delivered[len(delivered)-1]
			if last.Exchange == nil || last.Exchange.Request == nil || last.Exchange.Path != "/v1/webhooks/payments" ||
				last.Exchange.RequestID == "" || last.Exchange.Status != tc.code || last.Exchange.Reason != tc.reason {
				t.Fatalf("unexpected receipt: %+v", last.Exchange)
			}
			if last.Exchange.HMACTags != nil {
				t.Fatal("HMAC tags exposed with diagnostic option off")
			}
			var wire struct {
				Traces []struct {
					Action         string
					RequestHeaders map[string]string `json:"request_headers"`
					Exchange       struct {
						RequestHeaders  map[string]string `json:"request_headers"`
						ResponseHeaders map[string]string `json:"response_headers"`
					}
				}
			}
			if err := json.Unmarshal(raw, &wire); err != nil {
				t.Fatal(err)
			}
			for _, trace := range wire.Traces {
				switch trace.Action {
				case "create":
					if trace.RequestHeaders["Authorization"] != "[скрыто]" || trace.RequestHeaders["Idempotency-Key"] != "[скрыто]" {
						t.Fatal("operator request headers missing or sensitive")
					}
				case "register":
					if trace.Exchange.RequestHeaders["Content-Type"] != "application/json" || trace.Exchange.RequestHeaders["Authorization"] != "[скрыто]" || trace.Exchange.ResponseHeaders["X-Request-ID"] == "" {
						t.Fatal("registration exchange headers missing")
					}
				case "deliver", "fixture":
					if trace.Exchange.RequestHeaders["X-Webhook-Timestamp"] == "" || trace.Exchange.RequestHeaders["X-Webhook-Signature"] != "[скрыто]" ||
						trace.Exchange.ResponseHeaders["Content-Type"] != "application/json" || trace.Exchange.ResponseHeaders["X-Request-ID"] == "" {
						t.Fatal("webhook exchange headers missing or sensitive")
					}
				}
			}

			switch tc.id {
			case "happy":
				assertCheck(t, last.Exchange, "hmac", "passed")
				assertCheck(t, last.Exchange, "commit", "passed")
			case "repeat":
				assertCheck(t, last.Exchange, "dedup", "duplicate")
				assertCheck(t, last.Exchange, "commit", "skipped")
				first := delivered[0].Exchange
				if first == nil || first.Request == nil || first.RequestID == last.Exchange.RequestID ||
					first.Request.Fingerprint != last.Exchange.Request.Fingerprint {
					t.Fatal("repeat trace changed message identity")
				}
			case "forged", "modified":
				assertCheck(t, last.Exchange, "hmac", "failed")
				assertCheck(t, last.Exchange, "freshness", "skipped")
				assertCheck(t, last.Exchange, "payment", "skipped")
				if tc.id == "modified" && (last.Sender == nil || last.Sender.Fingerprint == last.Exchange.Request.Fingerprint) {
					t.Fatal("missing distinction between signed and received body")
				}
			case "expired":
				assertCheck(t, last.Exchange, "hmac", "passed")
				assertCheck(t, last.Exchange, "freshness", "failed")
				assertCheck(t, last.Exchange, "payment", "skipped")
				if last.Exchange.AgeMillis == nil || *last.Exchange.AgeMillis <= 20_000 {
					t.Fatal("missing measured age")
				}
			}
			audit := decode[struct{ Items []demo.Record }](t, out.Traces[len(out.Traces)-1].Response)
			if len(audit.Items) == 0 || audit.Items[len(audit.Items)-1].Reason != tc.reason || out.Traces[len(out.Traces)-3].Status != tc.code {
				t.Fatalf("audit=%+v traces=%+v", audit, out.Traces)
			}
		})
	}
	var state demo.State
	for _, action := range []string{"create", "register", "register", "confirm", "fixture", "read", "deliver", "read", "fixture", "deliver", "read", "audit"} {
		body, err := json.Marshal(map[string]any{"action": action, "scenario": "expired", "state": state})
		if err != nil {
			t.Fatal(err)
		}
		status, raw := call(t, server.URL+"/api/step", http.MethodPost, "", "", string(body))
		wantStatus(t, status, 200, raw)
		state = decode[demoReport](t, raw).State
	}
	if state.OrderStatus != "PAID" || state.Delivery != "duplicate" || len(state.AuditRefs) != 4 {
		t.Fatalf("mixed delivery state: %+v", state)
	}
	var expired demo.State
	for _, action := range []string{"create", "register", "confirm", "deliver", "read", "audit"} {
		if action == "deliver" {
			f.now.Add(21)
		}
		body, err := json.Marshal(map[string]any{"action": action, "state": expired})
		if err != nil {
			t.Fatal(err)
		}
		status, raw := call(t, server.URL+"/api/step", http.MethodPost, "", "", string(body))
		wantStatus(t, status, 200, raw)
		report := decode[demoReport](t, raw)
		expired = report.State
		if action == "deliver" {
			ex := report.Traces[0].Exchange
			if ex == nil || ex.Reason != "expired" {
				t.Fatal("manual delivery missed Shop verification")
			}
			assertCheck(t, ex, "freshness", "failed")
		}
		if action == "audit" {
			items := decode[struct{ Items []demo.Record }](t, report.Traces[0].Response).Items
			if len(items) != 1 || items[0].Reason != "expired" || expired.OrderStatus != "PENDING" {
				t.Fatalf("manual expiry: state=%+v audit=%+v", expired, items)
			}
		}
	}

	status, raw := call(t, server.URL+"/api/audit", http.MethodGet, "", "", "")
	wantStatus(t, status, 200, raw)
	if len(decode[[]demo.Record](t, raw)) == 0 {
		t.Fatal("audit view omitted rejections")
	}
	status, raw = call(t, server.URL+"/api/analysis", http.MethodPost, "", "", `{"question":"Что случилось?"}`)
	wantStatus(t, status, 422, raw)
}

type demoReport struct {
	State  demo.State
	Traces []demo.Trace
}

func assertCheck(t *testing.T, exchange *demotrace.Exchange, name, status string) {
	t.Helper()
	for _, check := range exchange.Checks {
		if check.Name == name && check.Status == status {
			return
		}
	}
	t.Fatalf("expected %s to be %s, got %+v", name, status, exchange.Checks)
}

func TestLocalPanelShowsFullWebhookTags(t *testing.T) {
	f := newFixtureWithHMACTags(t, true)
	shop, err := url.Parse(f.shop.URL)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := url.Parse(f.provider.URL)
	if err != nil {
		t.Fatal(err)
	}
	client, err := demo.LocalClient(map[string]string{
		"SHOP_HOST": shop.Hostname(), "SHOP_HOST_PORT": shop.Port(),
		"PROVIDER_HOST": provider.Hostname(), "PROVIDER_HOST_PORT": provider.Port(),
		"DEMO_TRACE_ENABLED": "1", "SHOP_ORDERS_TOKEN": f.ordersToken, "SHOP_AUDIT_TOKEN": f.auditToken,
		"PROVIDER_OPERATOR_TOKEN": f.operatorToken, "WEBHOOK_HMAC_KEY_HEX": hex.EncodeToString(f.key),
	})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(demo.Web(client, &demo.Analyzer{Read: client.Rejections}, frontend.Pages))
	t.Cleanup(server.Close)
	for _, tc := range []struct {
		scenario, orderStatus string
		webhookStatus         int
		match                 bool
	}{{"happy", "PAID", 200, true}, {"modified", "PENDING", 401, false}} {
		t.Run(tc.scenario, func(t *testing.T) {
			code, raw := call(t, server.URL+"/api/run", http.MethodPost, "", "", `{"scenario":"`+tc.scenario+`"}`)
			wantStatus(t, code, 200, raw)
			if bytes.Contains(raw, []byte(hex.EncodeToString(f.key))) {
				t.Fatal("HMAC key appeared in panel response")
			}
			out := decode[struct {
				State  demo.State
				Traces []struct {
					Action         string
					RequestHeaders map[string]string `json:"request_headers"`
					Sender         *demotrace.Message
					Exchange       struct {
						Status         int
						RequestHeaders map[string]string `json:"request_headers"`
						Request        *demotrace.Message
						Tags           struct {
							Received, Computed string
							Match              bool
						} `json:"hmac_tags"`
					}
				}
			}](t, raw)
			if out.State.OrderStatus != tc.orderStatus {
				t.Fatal("unexpected order status")
			}
			for _, trace := range out.Traces {
				if trace.Action == "create" {
					if _, err := uuid.Parse(trace.RequestHeaders["Idempotency-Key"]); err != nil || trace.RequestHeaders["Authorization"] != "[скрыто]" {
						t.Error("local trace must show order key and hide Authorization")
					}
				}
				if trace.Action != "deliver" && trace.Action != "fixture" {
					continue
				}
				tags := trace.Exchange.Tags
				if trace.Exchange.RequestHeaders["X-Webhook-Signature"] != tags.Received {
					t.Error("request headers must show the received HMAC tag")
				}
				if trace.Exchange.Request == nil || len(trace.Exchange.Request.Fingerprint) != 64 {
					t.Error("received body must have a full SHA-256 fingerprint")
				}
				if tc.scenario == "modified" && (trace.Sender == nil || len(trace.Sender.Fingerprint) != 64 ||
					trace.Exchange.Request != nil && trace.Sender.Fingerprint == trace.Exchange.Request.Fingerprint) {
					t.Error("modified body must show distinct full fingerprints")
				}
				for _, tag := range []string{tags.Received, tags.Computed} {
					if decoded, err := hex.DecodeString(tag); err != nil || len(decoded) != 32 {
						t.Fatal("expected both full HMAC-SHA256 tags")
					}
				}
				if trace.Exchange.Status != tc.webhookStatus || tags.Match != tc.match || (tags.Received == tags.Computed) != tc.match {
					t.Fatal("unexpected tag comparison or webhook decision")
				}
				return
			}
			t.Fatal("webhook trace not found")
		})
	}
}
