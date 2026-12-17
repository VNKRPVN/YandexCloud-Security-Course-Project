package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/shop/usecase"
)

type Handler struct {
	service *usecase.Service
	logger  *slog.Logger
}

func New(service *usecase.Service, ping func(context.Context) error, ordersToken, auditToken string, logger *slog.Logger) *httpx.Handler {
	h := Handler{service: service, logger: logger}
	router := httpx.NewHandler(logger)
	router.Handle("POST /v1/orders", httpx.RequireToken(ordersToken, auditToken, h.createOrder))
	router.Handle("GET /v1/orders/{order_id}", httpx.RequireToken(ordersToken, auditToken, h.getOrder))
	router.Handle("POST /v1/orders/{order_id}/payments", httpx.RequireToken(ordersToken, auditToken, h.registerPayment))
	router.Handle("GET /healthz", httpx.Health(ping))
	router.Handle("POST /v1/webhooks/payments", h.receiveWebhook)
	router.Handle("GET /v1/admin/webhook-audit", httpx.RequireToken(auditToken, ordersToken, h.audit))
	return router
}

func (h Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Values("Idempotency-Key")
	if len(key) != 1 || !httpx.UUID4(key[0]) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	body, status, reason := httpx.ReadJSON(r)
	if status != 0 {
		httpx.Error(w, r, status, reason)
		return
	}
	var input struct {
		Amount int64 `json:"amount_rub"`
	}
	if err := httpx.DecodeObject(body, &input, "amount_rub"); err != nil || !httpx.ValidAmount(input.Amount) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	order, created, err := h.service.CreateOrder(r.Context(), key[0], input.Amount)
	if err != nil {
		httpx.Failure(w, r, err)
		return
	}
	status = http.StatusOK
	if created {
		status = http.StatusCreated
	}
	h.logger.InfoContext(r.Context(), "order_create", "request_id", httpx.RequestID(r), "order_id", order.ID, "created", created)
	httpx.JSON(w, status, order)
}

func (h Handler) getOrder(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("order_id")
	if !httpx.UUID4(id) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	order, err := h.service.GetOrder(r.Context(), id)
	if err != nil {
		httpx.Failure(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, order)
}

func (h Handler) registerPayment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("order_id")
	if !httpx.UUID4(id) || !httpx.EmptyBody(r) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	result, created, err := h.service.RegisterPayment(r.Context(), id)
	if err != nil {
		httpx.Failure(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	h.logger.InfoContext(r.Context(), "payment_registration", "request_id", httpx.RequestID(r), "order_id", id, "payment_id", result.ID, "created", created)
	httpx.JSON(w, status, result)
}
