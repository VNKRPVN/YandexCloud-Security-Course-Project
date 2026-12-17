package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"example.com/courseproject/internal/demotrace"
	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/provider/domain"
	shop "example.com/courseproject/internal/shop/domain"
	"example.com/courseproject/internal/webhook"
	"github.com/google/uuid"
)

type Trace struct {
	RequestHeaders    map[string]string   `json:"request_headers,omitempty"`
	ResponseHeaders   map[string]string   `json:"response_headers,omitempty"`
	Action            string              `json:"action"`
	Service           string              `json:"service"`
	Method            string              `json:"method"`
	Path              string              `json:"path"`
	Status            int                 `json:"status"`
	RequestID         string              `json:"request_id,omitempty"`
	Request           json.RawMessage     `json:"request,omitempty"`
	Response          json.RawMessage     `json:"response,omitempty"`
	Reason            string              `json:"reason,omitempty"`
	Exchange          *demotrace.Exchange `json:"exchange,omitempty"`
	Sender            *demotrace.Message  `json:"sender,omitempty"`
	DetailUnavailable bool                `json:"detail_unavailable,omitempty"`
	Preparation       string              `json:"preparation,omitempty"`
}

type State struct {
	Amount      int64      `json:"amount_rub"`
	OrderID     string     `json:"order_id"`
	PaymentID   string     `json:"payment_id"`
	EventID     string     `json:"event_id"`
	OrderStatus string     `json:"status"`
	PaidAt      *time.Time `json:"paid_at"`
	Delivery    string     `json:"delivery"`
	AuditRefs   []AuditRef `json:"audit_refs"`
}

type AuditRef struct {
	RequestID string `json:"request_id"`
	Reason    string `json:"reason_code"`
}

type Client struct {
	shop, provider string
	values         map[string]string
	http           *http.Client
	showOrderKey   bool
}

func New(shop, provider string, values map[string]string, httpClient *http.Client) *Client {
	return &Client{shop: shop, provider: provider, values: values, http: httpClient}
}

type Scenario struct {
	ID, Title string
	Actions   []string
}

func Scenarios() []Scenario {
	return []Scenario{
		{"happy", "Штатная оплата", []string{"create", "register", "confirm", "read", "deliver", "read", "audit"}},
		{"repeat", "Повторная доставка", []string{"create", "register", "confirm", "read", "deliver", "read", "deliver", "read", "audit"}},
		{"forged", "Поддельное уведомление", []string{"create", "register", "confirm", "fixture", "read", "audit"}},
		{"modified", "Изменённое уведомление", []string{"create", "register", "confirm", "fixture", "read", "audit"}},
		{"expired", "Просроченное уведомление", []string{"create", "register", "confirm", "fixture", "read", "audit"}},
	}
}

func Plan(id string) (Scenario, bool) {
	for _, plan := range Scenarios() {
		if plan.ID == id {
			return plan, true
		}
	}
	return Scenario{}, false
}

func (c *Client) Run(ctx context.Context, scenario string, state *State, before func(string) error, after func(Trace)) error {
	plan, ok := Plan(scenario)
	if !ok {
		return errors.New("неизвестный сценарий")
	}
	for _, action := range plan.Actions {
		if before != nil {
			if err := before(action); err != nil {
				return err
			}
		}
		trace, err := c.Step(ctx, action, scenario, state)
		if after != nil && trace.Action != "" {
			after(trace)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", action, err)
		}
		if action == "deliver" && state.Delivery == "rejected" {
			return errors.New("магазин отклонил штатную доставку")
		}
	}
	return nil
}

const auditEnv = "SHOP_AUDIT_TOKEN"

type step struct {
	service, method, path, token string
	body                         json.RawMessage
	headers                      http.Header
	expected                     int
	signed                       *demotrace.Message
}

func (c *Client) Step(ctx context.Context, action, scenario string, state *State) (Trace, error) {
	if len(state.AuditRefs) > 100 {
		return Trace{}, errors.New("слишком много записей аудита")
	}
	spec, err := c.prepare(action, scenario, state)
	if err != nil {
		return Trace{}, err
	}
	trace := Trace{Action: action, Service: spec.service, Method: spec.method, Path: spec.path, Request: spec.body}
	var exchangeID string
	if c.values["DEMO_TRACE_ENABLED"] == "1" {
		switch action {
		case "register", "confirm", "deliver", "fixture":
			exchangeID = uuid.NewString()
			if spec.headers == nil {
				spec.headers = make(http.Header)
			}
			spec.headers.Set(demotrace.Header, exchangeID)
		}
	}
	if err := c.send(ctx, spec, &trace); err != nil {
		return trace, err
	}
	if exchangeID != "" {
		trace.Sender = spec.signed
		if action == "fixture" {
			trace.Preparation = scenario
		}
		c.collectExchange(ctx, exchangeID, &trace)
	}
	if trace.Status != spec.expected && (action != "register" || trace.Status != http.StatusOK) {
		return trace, fmt.Errorf("HTTP %d, ожидался %d", trace.Status, spec.expected)
	}
	err = c.observe(action, scenario, state, &trace)
	return trace, err
}

func (c *Client) collectExchange(ctx context.Context, id string, t *Trace) {
	service, token := "provider", "PROVIDER_OPERATOR_TOKEN"
	if t.Action == "fixture" || t.Action == "deliver" {
		service, token = "shop", auditEnv
	}
	t.Exchange = c.exchange(ctx, id, service, token)
	t.DetailUnavailable = t.Exchange == nil
	if t.Action == "deliver" {
		sent := c.exchange(ctx, id, "provider", "PROVIDER_OPERATOR_TOKEN")
		if sent != nil {
			t.Sender = sent.Request
		}
	}
}

func (c *Client) exchange(ctx context.Context, id, service, token string) *demotrace.Exchange {
	var trace Trace
	err := c.send(ctx, step{service: service, method: http.MethodGet, path: demotrace.Route + id, token: token}, &trace)
	var result demotrace.Exchange
	if err != nil || trace.Status != http.StatusOK || json.Unmarshal(trace.Response, &result) != nil {
		return nil
	}
	return &result
}

func (c *Client) prepare(action, scenario string, s *State) (step, error) {
	if action == "create" {
		amount := s.Amount
		if amount == 0 {
			amount = 5000
		}
		if !httpx.ValidAmount(amount) {
			return step{}, errors.New("сумма заказа вне допустимого диапазона")
		}
		body := json.RawMessage(fmt.Sprintf("{\"amount_rub\":%d}", amount))
		return step{"shop", http.MethodPost, "/v1/orders", "SHOP_ORDERS_TOKEN", body,
			http.Header{"Idempotency-Key": []string{uuid.NewString()}}, 201, nil}, nil
	}
	if !httpx.UUID4(s.OrderID) {
		return step{}, errors.New("сначала создайте заказ")
	}
	order := "/v1/orders/" + s.OrderID
	switch action {
	case "register":
		return step{"shop", http.MethodPost, order + "/payments", "SHOP_ORDERS_TOKEN", nil, nil, 201, nil}, nil
	case "read":
		return step{"shop", http.MethodGet, order, "SHOP_ORDERS_TOKEN", nil, nil, 200, nil}, nil
	case "audit":
		if len(s.AuditRefs) == 0 {
			return step{}, errors.New("сначала выполните доставку")
		}
		return step{"shop", http.MethodGet, "/v1/admin/webhook-audit?limit=100", auditEnv, nil, nil, 200, nil}, nil
	}
	if !httpx.UUID4(s.PaymentID) {
		return step{}, errors.New("сначала зарегистрируйте платёж")
	}
	payment := "/v1/demo/payments/" + s.PaymentID
	if action == "confirm" {
		return step{"provider", http.MethodPost, payment + "/confirm", "PROVIDER_OPERATOR_TOKEN", nil, nil, 200, nil}, nil
	}
	switch action {
	case "deliver":
		return step{"provider", http.MethodPost, payment + "/deliver", "PROVIDER_OPERATOR_TOKEN", nil, nil, 200, nil}, nil
	case "fixture":
		if !httpx.UUID4(s.EventID) {
			return step{}, errors.New("укажите UUID события или подтвердите оплату")
		}
		return c.fixture(scenario, *s)
	default:
		return step{}, errors.New("неизвестная команда")
	}
}

func (c *Client) send(ctx context.Context, s step, t *Trace) error {
	base := c.shop
	if s.service == "provider" {
		base = c.provider
	}
	request, err := http.NewRequestWithContext(ctx, s.method, base+s.path, bytes.NewReader(s.body))
	if err != nil {
		return errors.New("некорректный HTTP-запрос")
	}
	if s.body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if s.token != "" {
		if c.values[s.token] == "" {
			return fmt.Errorf("настройка %s пуста", s.token)
		}
		request.Header.Set("Authorization", "Bearer "+c.values[s.token])
	}
	for name, values := range s.headers {
		for _, value := range values {
			request.Header.Add(name, value)
		}
	}
	t.RequestHeaders = demotrace.Headers(request.Header)
	if c.showOrderKey && s.service == "shop" && s.method == http.MethodPost && s.path == "/v1/orders" {
		if key := request.Header.Get("Idempotency-Key"); httpx.UUID4(key) {
			t.RequestHeaders["Idempotency-Key"] = key
		}
	}
	res, err := c.http.Do(request)
	if err != nil {
		return fmt.Errorf("%s недоступен", s.service)
	}
	defer func() { _ = res.Body.Close() }()
	t.Status = res.StatusCode
	t.ResponseHeaders = demotrace.Headers(res.Header)
	t.RequestID = res.Header.Get("X-Request-ID")
	raw, err := io.ReadAll(io.LimitReader(res.Body, 256*1024+1))
	if err != nil || len(raw) > 256*1024 || !json.Valid(raw) {
		return errors.New("сервис вернул некорректный ответ")
	}
	t.Response = raw
	return nil
}

func (c *Client) observe(action, scenario string, s *State, t *Trace) error {
	switch action {
	case "create", "read":
		var order shop.Order
		if json.Unmarshal(t.Response, &order) != nil || !httpx.UUID4(order.ID) {
			return errors.New("в ответе отсутствует корректный заказ")
		}
		if action == "create" {
			if order.Status != "PENDING" || order.PaymentID != nil || order.PaidAt != nil {
				return errors.New("начальное состояние заказа отличается")
			}
			*s = State{OrderID: order.ID, Amount: order.Amount, OrderStatus: order.Status}
			return nil
		}
		if order.ID != s.OrderID {
			return errors.New("ответ относится к другому заказу")
		}
		want := "PENDING"
		if s.OrderStatus == "PAID" || s.Delivery == "processed" || s.Delivery == "duplicate" {
			want = "PAID"
		}
		if s.OrderStatus != "" && (order.Status != want || (want == "PAID") != (order.PaidAt != nil)) {
			return fmt.Errorf("ожидалось состояние заказа %s", want)
		}
		if s.PaidAt != nil && (order.PaidAt == nil || !s.PaidAt.Equal(*order.PaidAt)) {
			return errors.New("повтор изменил время оплаты")
		}
		s.OrderStatus, s.PaidAt, s.Amount = order.Status, order.PaidAt, order.Amount
		if s.PaymentID == "" && order.PaymentID != nil {
			s.PaymentID = *order.PaymentID
		}
	case "register":
		var payment webhook.PaymentID
		if json.Unmarshal(t.Response, &payment) != nil || !httpx.UUID4(payment.ID) {
			return errors.New("в ответе отсутствует платёж")
		}
		s.PaymentID = payment.ID
	case "confirm":
		var payment domain.Payment
		if json.Unmarshal(t.Response, &payment) != nil || payment.ID != s.PaymentID || payment.Status != "SUCCEEDED" ||
			payment.EventID == nil || !httpx.UUID4(*payment.EventID) {
			return errors.New("оплата не подтверждена как ожидалось")
		}
		s.EventID = *payment.EventID
	case "deliver":
		var delivery domain.DeliveryResult
		if json.Unmarshal(t.Response, &delivery) != nil || delivery.EventID == nil || !httpx.UUID4(*delivery.EventID) ||
			delivery.Delivery.HTTPStatus == nil || delivery.Delivery.RequestID == nil {
			return errors.New("магазин не подтвердил результат доставки")
		}
		if s.EventID != "" && *delivery.EventID != s.EventID {
			return errors.New("провайдер доставил сохранённое событие с другим UUID")
		}
		s.EventID = *delivery.EventID
		status := *delivery.Delivery.HTTPStatus
		if status >= 400 && status < 500 && delivery.Delivery.Outcome == "rejected" {
			s.Delivery = "rejected"
			s.AuditRefs = append(s.AuditRefs, AuditRef{RequestID: *delivery.Delivery.RequestID})
			return nil
		}
		if status != http.StatusOK {
			return errors.New("магазин не подтвердил доставку")
		}
		want := "processed"
		if s.OrderStatus == "PAID" || s.Delivery == "processed" || s.Delivery == "duplicate" {
			want = "duplicate"
		}
		if s.OrderStatus != "" && delivery.Delivery.Outcome != want {
			return fmt.Errorf("ожидался результат %s", want)
		}
		s.Delivery = delivery.Delivery.Outcome
		reason := "accepted"
		if s.Delivery == "duplicate" {
			reason = "duplicate"
		}
		s.AuditRefs = append(s.AuditRefs, AuditRef{*delivery.Delivery.RequestID, reason})
		s.OrderStatus = "PAID"
	case "fixture":
		var payload struct {
			Error string `json:"error"`
			ID    string `json:"request_id"`
		}
		reason := "invalid_webhook"
		if scenario == "expired" {
			reason = "webhook_rejected"
		}
		if json.Unmarshal(t.Response, &payload) != nil || payload.Error != reason || !httpx.UUID4(payload.ID) {
			return errors.New("отказ не соответствует контракту")
		}
		s.Delivery = "rejected"
		cause := "invalid_signature"
		if scenario == "expired" {
			cause = "expired"
		}
		s.AuditRefs = append(s.AuditRefs, AuditRef{payload.ID, cause})
	case "audit":
		return selectAudit(s, t)
	}
	return nil
}

func selectAudit(s *State, t *Trace) error {
	var response struct {
		Items []shop.Audit `json:"items"`
	}
	if json.Unmarshal(t.Response, &response) != nil {
		return errors.New("некорректный журнал")
	}
	items := make([]shop.Audit, 0, len(s.AuditRefs))
	for _, ref := range s.AuditRefs {
		for _, item := range response.Items {
			if item.RequestID != ref.RequestID {
				continue
			}
			if ref.Reason != "" && item.Reason != ref.Reason {
				return fmt.Errorf("в журнале ожидалась причина %s", ref.Reason)
			}
			items = append(items, item)
			break
		}
	}
	if len(items) != len(s.AuditRefs) {
		return errors.New("не найдены записи аудита этого прогона")
	}
	t.Response, _ = json.Marshal(struct {
		Items []shop.Audit `json:"items"`
	}{items})
	return nil
}

func (c *Client) fixture(scenario string, s State) (step, error) {
	switch scenario {
	case "forged", "modified", "expired":
	default:
		return step{}, errors.New("выберите сценарий ожидаемого отказа")
	}
	if !httpx.ValidAmount(s.Amount) {
		return step{}, errors.New("некорректная сумма учебного заказа")
	}
	key, err := DecodeKey(c.values["WEBHOOK_HMAC_KEY_HEX"])
	if err != nil {
		return step{}, err
	}
	now := time.Now()
	status := 401
	if scenario == "expired" {
		now = now.Add(-webhook.MaxAge - 5*time.Second)
		status = 422
	}
	stamp := strconv.FormatInt(now.Unix(), 10)
	event := webhook.Event{ID: s.EventID, Type: webhook.Succeeded, OrderID: s.OrderID, PaymentID: s.PaymentID, Amount: s.Amount}
	body, err := json.Marshal(event)
	if err != nil {
		return step{}, err
	}
	signature := webhook.Sign(key, stamp, body)
	var signed *demotrace.Message
	if c.values["DEMO_TRACE_ENABLED"] == "1" && scenario != "forged" {
		signed = demotrace.Webhook(body, []string{stamp})
	}
	if scenario == "forged" {
		signature = fmt.Sprintf("%064d", 0)
	}
	if scenario == "modified" {
		event.Amount++
		if !httpx.ValidAmount(event.Amount) {
			event.Amount = s.Amount - 1
		}
		body, err = json.Marshal(event)
		if err != nil {
			return step{}, err
		}
	}
	return step{"shop", http.MethodPost, "/v1/webhooks/payments", "", body,
		http.Header{"X-Webhook-Timestamp": []string{stamp}, "X-Webhook-Signature": []string{signature}}, status, signed}, nil
}
