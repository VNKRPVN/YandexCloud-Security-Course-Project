package demo_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/courseproject/internal/demo"
)

func TestCreateStepReadsActualShopResponse(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data map[string]int
		if r.Method != "POST" || r.URL.Path != "/v1/orders" || r.Header.Get("Idempotency-Key") == "" || json.NewDecoder(r.Body).Decode(&data) != nil || data["amount_rub"] != 5000 {
			http.Error(w, "wrong request", 400)
			return
		}
		w.WriteHeader(201)
		_, _ = w.Write([]byte(`{"order_id":"` + id + `","status":"PENDING","amount_rub":5000}`))
	}))
	t.Cleanup(shop.Close)
	d := demo.New(shop.URL, shop.URL, map[string]string{"SHOP_ORDERS_TOKEN": "fixture"}, shop.Client())
	var state demo.State
	trace, err := d.Step(t.Context(), "create", "happy", &state)
	if err != nil || trace.Status != 201 || state.OrderID != id {
		t.Fatalf("state=%+v trace=%+v err=%v", state, trace, err)
	}
}
