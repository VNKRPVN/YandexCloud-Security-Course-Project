package webhookclient_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/provider/webhookclient"
)

func TestDeliveryReportsSingleAttemptResult(t *testing.T) {
	const id = "44444444-4444-4444-8444-444444444444"
	for _, tc := range []struct {
		status        int
		body, outcome string
	}{
		{200, `{"result":"processed","request_id":"` + id + `"}`, "processed"},
		{422, `{"error":"webhook_rejected","request_id":"` + id + `"}`, "rejected"},
		{503, `{"error":"temporarily_unavailable","request_id":"` + id + `"}`, "receiver_unavailable"},
		{200, `{"result":"unexpected","request_id":"` + id + `"}`, "receiver_error"},
		{200, "bad JSON", "receiver_error"},
	} {
		t.Run(fmt.Sprint(tc.status, tc.outcome), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			client := webhookclient.New(server.URL, []byte("synthetic test key"), httpx.Client(time.Second))
			result := client.Deliver(t.Context(), time.Now(), []byte("{}"))
			if result.Outcome != tc.outcome || result.HTTPStatus == nil || *result.HTTPStatus != tc.status {
				t.Fatalf("unexpected result = %+v", result)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	client := webhookclient.New("http://127.0.0.1:1", []byte("synthetic test key"), httpx.Client(time.Second))
	if result := client.Deliver(ctx, time.Now(), []byte("{}")); result.Outcome != "transport_error" || result.HTTPStatus != nil {
		t.Fatalf("unexpected transport result = %+v", result)
	}
}
