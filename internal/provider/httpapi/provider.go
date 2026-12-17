package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"example.com/courseproject/internal/demotrace"
	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/provider/usecase"
	"example.com/courseproject/internal/webhook"
)

type Handler struct {
	service *usecase.Service
	logger  *slog.Logger
}

func New(service *usecase.Service, ping func(context.Context) error, operator, registration string, logger *slog.Logger) *httpx.Handler {
	h := Handler{service: service, logger: logger}
	router := httpx.NewHandler(logger)
	router.Handle("GET /healthz", httpx.Health(ping))
	router.Handle("POST /v1/payments", httpx.RequireToken(registration, operator, h.register))
	router.Handle("GET /v1/demo/payments/{payment_id}", httpx.RequireToken(operator, registration, h.get))
	router.Handle("POST /v1/demo/payments/{payment_id}/confirm", httpx.RequireToken(operator, registration, h.confirm))
	router.Handle("POST /v1/demo/payments/{payment_id}/deliver", httpx.RequireToken(operator, registration, h.deliver))
	return router
}

func (h Handler) register(w http.ResponseWriter, r *http.Request) {
	body, status, reason := httpx.ReadJSON(r)
	if status != 0 {
		httpx.Error(w, r, status, reason)
		return
	}
	var input webhook.PaymentRequest
	if err := httpx.DecodeObject(body, &input, "payment_id", "order_id", "amount_rub"); err != nil ||
		!httpx.UUID4(input.PaymentID) || !httpx.UUID4(input.OrderID) || !httpx.ValidAmount(input.Amount) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	created, err := h.service.Register(r.Context(), input)
	if err != nil {
		httpx.Failure(w, r, err)
		return
	}
	status = http.StatusOK
	if created {
		status = http.StatusCreated
	}
	h.logger.InfoContext(r.Context(), "payment_registered", "request_id", httpx.RequestID(r), "payment_id", input.PaymentID, "order_id", input.OrderID, "created", created)
	result := webhook.PaymentID{ID: input.PaymentID}
	if demotrace.Enabled(r.Context()) {
		demotrace.Record(r.Context(), demotrace.Exchange{Method: r.Method, Path: r.URL.Path, Status: status,
			RequestHeaders: demotrace.Headers(r.Header), ResponseHeaders: demotrace.JSONHeaders(w.Header()), RequestID: httpx.RequestID(r),
			Request: &demotrace.Message{Body: demotrace.JSON(input)}, Response: demotrace.JSON(result)})
	}
	httpx.JSON(w, status, result)
}

func (h Handler) get(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("payment_id")
	if !httpx.UUID4(id) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	result, err := h.service.Get(r.Context(), id)
	if err != nil {
		httpx.Failure(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, result)
}

func (h Handler) confirm(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("payment_id")
	if !httpx.UUID4(id) || !httpx.EmptyBody(r) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	result, err := h.service.Confirm(r.Context(), id)
	if err != nil {
		httpx.Failure(w, r, err)
		return
	}
	h.logger.InfoContext(r.Context(), "payment_confirmed", "request_id", httpx.RequestID(r), "payment_id", result.ID, "event_id", result.EventID)
	if demotrace.Enabled(r.Context()) && result.EventAt != nil {
		stamp := strconv.FormatInt(result.EventAt.Unix(), 10)
		demotrace.Record(r.Context(), demotrace.Exchange{Method: r.Method, Path: r.URL.Path, Status: http.StatusOK, RequestID: httpx.RequestID(r), Request: demotrace.Webhook(result.Body, []string{stamp})})
	}
	httpx.JSON(w, http.StatusOK, result)
}

func (h Handler) deliver(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("payment_id")
	if !httpx.UUID4(id) || !httpx.EmptyBody(r) {
		httpx.Error(w, r, http.StatusBadRequest, "invalid_request")
		return
	}
	result, err := h.service.Deliver(r.Context(), id)
	if err != nil {
		httpx.Failure(w, r, err)
		return
	}
	h.logger.InfoContext(r.Context(), "webhook_delivery", "request_id", httpx.RequestID(r), "payment_id", result.ID, "event_id", result.EventID, "outcome", result.Delivery.Outcome, "receiver_request_id", result.Delivery.RequestID)
	httpx.JSON(w, http.StatusOK, result)
}
