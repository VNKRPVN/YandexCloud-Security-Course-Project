package httpapi

import (
	"net/http"
	"strconv"
	"time"

	"example.com/courseproject/internal/demotrace"
	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/shop/domain"
	"example.com/courseproject/internal/webhook"
)

func (h Handler) receiveWebhook(w http.ResponseWriter, r *http.Request) {
	body, _, reason := httpx.ReadJSON(r)
	var tags *webhook.TagComparison
	if demotrace.ShowHMACTags(r.Context()) {
		tags = &webhook.TagComparison{}
	}
	audit, err := h.service.Receive(r.Context(), domain.WebhookInput{
		RequestID: httpx.RequestID(r), Body: body, Rejection: reason,
		Timestamps: r.Header.Values("X-Webhook-Timestamp"), Signatures: r.Header.Values("X-Webhook-Signature"),
	}, tags)
	if err != nil {
		httpx.Failure(w, r, err)
		return
	}
	h.logger.InfoContext(r.Context(), "webhook_decision", "request_id", audit.RequestID, "outcome", audit.Outcome, "reason_code", audit.Reason)
	status := http.StatusOK
	var response any = webhook.Result{Outcome: audit.Outcome, RequestID: audit.RequestID}
	if audit.Outcome == domain.Rejected {
		var code string
		status, code = rejection(audit.Reason)
		response = map[string]string{"error": code, "request_id": audit.RequestID}
	}
	if demotrace.Enabled(r.Context()) {
		request := demotrace.Webhook(body, r.Header.Values("X-Webhook-Timestamp"))
		var age *int64
		checks := demotrace.WebhookChecks(audit.Reason, reason != "")
		if request.Timestamp != nil && checks[3].Status != "skipped" {
			milliseconds := audit.ReceivedAt.Sub(time.Unix(*request.Timestamp, 0)).Milliseconds()
			age = &milliseconds
		}
		headers := demotrace.Headers(r.Header)
		if tags != nil && tags.Computed == "" {
			tags = nil
		}
		if tags != nil {
			headers["X-Webhook-Signature"] = tags.Received
		}
		demotrace.Record(r.Context(), demotrace.Exchange{HMACTags: tags, Method: r.Method, Path: r.URL.Path, Status: status,
			RequestHeaders: headers, ResponseHeaders: demotrace.JSONHeaders(w.Header()), RequestID: audit.RequestID,
			Request: request, Response: demotrace.JSON(response), Reason: audit.Reason, CheckedAt: &audit.ReceivedAt, AgeMillis: age,
			MaxAgeSeconds: int64(webhook.MaxAge / time.Second), Checks: checks})
	}
	httpx.JSON(w, status, response)
}

func rejection(reason string) (int, string) {
	switch reason {
	case "invalid_request":
		return http.StatusBadRequest, reason
	case "invalid_timestamp_header", "invalid_signature":
		return http.StatusUnauthorized, "invalid_webhook"
	case "unsupported_media_type":
		return http.StatusUnsupportedMediaType, reason
	case "payload_too_large":
		return http.StatusRequestEntityTooLarge, reason
	case "event_id_conflict", "payment_already_processed":
		return http.StatusConflict, "conflict"
	default:
		return http.StatusUnprocessableEntity, "webhook_rejected"
	}
}

func (h Handler) audit(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if values, found := r.URL.Query()["limit"]; found {
		if len(values) != 1 {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_request")
			return
		}
		n, err := strconv.Atoi(values[0])
		if err != nil || n < 1 || n > 100 {
			httpx.Error(w, r, http.StatusBadRequest, "invalid_request")
			return
		}
		limit = n
	}
	items, err := h.service.ListAudit(r.Context(), limit)
	if err != nil {
		httpx.Failure(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, struct {
		Items []domain.Audit `json:"items"`
	}{items})
}
