package integration_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"example.com/courseproject/internal/demotrace"
	"example.com/courseproject/internal/httpx"
	providerdomain "example.com/courseproject/internal/provider/domain"
	providerhttp "example.com/courseproject/internal/provider/httpapi"
	providerdb "example.com/courseproject/internal/provider/postgres"
	providerusecase "example.com/courseproject/internal/provider/usecase"
	"example.com/courseproject/internal/provider/webhookclient"
	shopdomain "example.com/courseproject/internal/shop/domain"
	shophttp "example.com/courseproject/internal/shop/httpapi"
	shopdb "example.com/courseproject/internal/shop/postgres"
	"example.com/courseproject/internal/shop/providerclient"
	shopusecase "example.com/courseproject/internal/shop/usecase"
	"example.com/courseproject/internal/webhook"
	"github.com/google/uuid"
)

type fixture struct {
	shop, provider                                            *httptest.Server
	ordersToken, auditToken, operatorToken, registrationToken string
	key                                                       []byte
	now                                                       atomic.Int64
	registrations, deliveries                                 atomic.Int32
	failFirst                                                 atomic.Bool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixtureWithHMACTags(t, false)
}

func newFixtureWithHMACTags(t *testing.T, showHMACTags bool) *fixture {
	t.Helper()
	shopCfg, providerCfg := testConfig(t, "shop"), testConfig(t, "provider")
	shopPool, providerPool := testPool(t, shopCfg.DatabaseURL), testPool(t, providerCfg.DatabaseURL)
	f := &fixture{ordersToken: shopCfg.OperatorToken, auditToken: shopCfg.SecondaryToken,
		operatorToken: providerCfg.OperatorToken, registrationToken: providerCfg.RegistrationToken, key: shopCfg.Key}
	baseline := time.Now()
	f.now.Store(baseline.Unix())
	now := func() time.Time { return time.Unix(f.now.Load(), int64(baseline.Nanosecond())).UTC() }
	f.shop = httptest.NewUnstartedServer(nil)
	t.Cleanup(f.shop.Close)
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	sender := webhookclient.New("http://"+f.shop.Listener.Addr().String()+"/v1/webhooks/payments", providerCfg.Key, httpx.Client(time.Second))
	providerRouter := providerhttp.New(providerusecase.New(providerdb.New(providerPool), sender, now),
		providerPool.Ping, providerCfg.OperatorToken, providerCfg.RegistrationToken, logger)
	f.provider = httptest.NewServer(demotrace.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/payments" {
			f.registrations.Add(1)
			if f.failFirst.Swap(false) {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
		}
		providerRouter.ServeHTTP(w, r)
	}), f.operatorToken, f.registrationToken, false))
	t.Cleanup(f.provider.Close)
	reg := providerclient.New(f.provider.URL, shopCfg.RegistrationToken, httpx.Client(time.Second))
	shopRouter := shophttp.New(shopusecase.New(shopdb.New(shopPool), reg, shopCfg.Key, now),
		shopPool.Ping, shopCfg.OperatorToken, shopCfg.SecondaryToken, logger)
	f.shop.Config.Handler = demotrace.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/webhooks/payments" {
			f.deliveries.Add(1)
		}
		shopRouter.ServeHTTP(w, r)
	}), f.auditToken, f.ordersToken, showHMACTags)
	f.shop.Start()
	return f
}

func (f *fixture) createOrder(t *testing.T) shopdomain.Order {
	t.Helper()
	status, body := call(t, f.shop.URL+"/v1/orders", http.MethodPost, f.ordersToken, uuid.NewString(), `{"amount_rub":5000}`)
	wantStatus(t, status, 201, body)
	return decode[shopdomain.Order](t, body)
}

func (f *fixture) order(t *testing.T, id string) shopdomain.Order {
	t.Helper()
	status, body := call(t, f.shop.URL+"/v1/orders/"+id, http.MethodGet, f.ordersToken, "", "")
	wantStatus(t, status, 200, body)
	return decode[shopdomain.Order](t, body)
}

func (f *fixture) startPayment(t *testing.T, orderID string) string {
	t.Helper()
	status, body := call(t, f.shop.URL+"/v1/orders/"+orderID+"/payments", http.MethodPost, f.ordersToken, "", "")
	wantStatus(t, status, 201, body)
	return decode[webhook.PaymentID](t, body).ID
}

func (f *fixture) confirm(t *testing.T, id string) providerdomain.Payment {
	t.Helper()
	status, body := call(t, f.provider.URL+"/v1/demo/payments/"+id+"/confirm", http.MethodPost, f.operatorToken, "", "")
	wantStatus(t, status, 200, body)
	return decode[providerdomain.Payment](t, body)
}

func (f *fixture) deliver(t *testing.T, id string) providerdomain.Delivery {
	t.Helper()
	status, body := call(t, f.provider.URL+"/v1/demo/payments/"+id+"/deliver", http.MethodPost, f.operatorToken, "", "")
	wantStatus(t, status, 200, body)
	return decode[providerdomain.DeliveryResult](t, body).Delivery
}

func TestRegistrationIsOnlyTriggeredByExplicitCommand(t *testing.T) {
	f := newFixture(t)
	order := f.createOrder(t)
	if f.registrations.Load() != 0 || order.PaymentID != nil {
		t.Fatal("order creation registered a payment")
	}
	f.failFirst.Store(true)
	registrationURL := f.shop.URL + "/v1/orders/" + order.ID + "/payments"
	status, body := call(t, registrationURL, http.MethodPost, f.ordersToken, "", "")
	wantStatus(t, status, 503, body)
	first := f.order(t, order.ID).PaymentID
	if first == nil || f.registrations.Load() != 1 {
		t.Fatal("registration did not persist the ID or tried more than once")
	}
	paymentID := f.startPayment(t, order.ID)
	if paymentID != *first || f.registrations.Load() != 2 {
		t.Fatal("explicit retry changed the ID or sent unexpected requests")
	}
	status, body = call(t, registrationURL, http.MethodPost, f.ordersToken, "", "")
	wantStatus(t, status, 200, body)
	if decode[webhook.PaymentID](t, body).ID != paymentID || f.registrations.Load() != 2 {
		t.Fatal("confirmed registration was sent to provider again")
	}
}

func TestManualPaymentFlowAndDuplicate(t *testing.T) {
	f := newFixture(t)
	order := f.createOrder(t)
	paymentID := f.startPayment(t, order.ID)
	if status, body := call(t, f.provider.URL+"/v1/demo/payments/"+paymentID+"/deliver", http.MethodPost, f.operatorToken, "", ""); status != 409 {
		t.Fatalf("unconfirmed delivery: %d %s", status, body)
	}
	event := f.confirm(t, paymentID)
	repeatedConfirm := f.confirm(t, paymentID)
	if event.EventID == nil || repeatedConfirm.EventID == nil || *event.EventID != *repeatedConfirm.EventID || f.deliveries.Load() != 0 {
		t.Fatal("confirmation sent a webhook or created a second event")
	}
	if got := f.order(t, order.ID); got.Status != "PENDING" {
		t.Fatal("order paid before delivery")
	}
	first := f.deliver(t, paymentID)
	if first.Outcome != "processed" || first.RequestID == nil {
		t.Fatalf("first delivery = %+v", first)
	}
	paid := f.order(t, order.ID)
	if paid.Status != "PAID" || paid.PaidAt == nil {
		t.Fatal("order is not paid")
	}
	f.now.Add(10)
	repeat := f.deliver(t, paymentID)
	if repeat.Outcome != "duplicate" || repeat.RequestID == nil || f.deliveries.Load() != 2 {
		t.Fatalf("repeat delivery = %+v", repeat)
	}
	if got := f.order(t, order.ID); got.PaidAt == nil || !got.PaidAt.Equal(*paid.PaidAt) {
		t.Fatal("repeat modified payment time")
	}
}
