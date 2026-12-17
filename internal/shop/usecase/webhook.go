package usecase

import (
	"context"
	"crypto/sha256"
	"time"

	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/shop/domain"
	"example.com/courseproject/internal/webhook"
)

type Webhooks interface {
	RecordAudit(context.Context, domain.Audit) error
	ApplyWebhook(context.Context, webhook.Event, time.Time, [sha256.Size]byte, domain.Audit) (domain.Audit, error)
	ListAudit(context.Context, int) ([]domain.Audit, error)
}

func (s *Service) Receive(ctx context.Context, input domain.WebhookInput, tags *webhook.TagComparison) (domain.Audit, error) {
	audit := domain.Audit{RequestID: input.RequestID, ReceivedAt: s.now().UTC(), Outcome: domain.Rejected}
	if input.Rejection != "" {
		return s.reject(ctx, audit, input.Rejection)
	}
	eventTime, reason := webhook.Verify(s.key, input.Timestamps, input.Signatures, input.Body, audit.ReceivedAt, tags)
	if reason != "" {
		return s.reject(ctx, audit, reason)
	}
	var event webhook.Event
	err := httpx.DecodeObject(input.Body, &event, "event_id", "type", "order_id", "payment_id", "amount_rub")
	if err != nil || !httpx.UUID4(event.ID) || !httpx.UUID4(event.OrderID) ||
		!httpx.UUID4(event.PaymentID) || !httpx.ValidAmount(event.Amount) {
		return s.reject(ctx, audit, "invalid_request")
	}
	audit.EventID, audit.OrderID, audit.PaymentID = &event.ID, &event.OrderID, &event.PaymentID
	return s.webhooks.ApplyWebhook(ctx, event, eventTime, sha256.Sum256(input.Body), audit)
}

func (s *Service) reject(ctx context.Context, audit domain.Audit, reason string) (domain.Audit, error) {
	audit.Reason = reason
	return audit, s.webhooks.RecordAudit(ctx, audit)
}

func (s *Service) ListAudit(ctx context.Context, limit int) ([]domain.Audit, error) {
	return s.webhooks.ListAudit(ctx, limit)
}
