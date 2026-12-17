package usecase

import (
	"context"
	"time"

	"example.com/courseproject/internal/fault"
	"example.com/courseproject/internal/provider/domain"
	"example.com/courseproject/internal/webhook"
)

type Store interface {
	Register(context.Context, webhook.PaymentRequest) (bool, error)
	Get(context.Context, string) (domain.Payment, error)
	Confirm(context.Context, string, time.Time) (domain.Payment, error)
}

type Sender interface {
	Deliver(context.Context, time.Time, []byte) domain.Delivery
}

type Service struct {
	store  Store
	sender Sender
	now    func() time.Time
}

func New(store Store, sender Sender, now func() time.Time) *Service {
	return &Service{store: store, sender: sender, now: now}
}

func (s *Service) Register(ctx context.Context, input webhook.PaymentRequest) (bool, error) {
	return s.store.Register(ctx, input)
}

func (s *Service) Get(ctx context.Context, id string) (domain.Payment, error) {
	return s.store.Get(ctx, id)
}

func (s *Service) Confirm(ctx context.Context, id string) (domain.Payment, error) {
	return s.store.Confirm(ctx, id, s.now().UTC().Truncate(time.Second))
}

func (s *Service) Deliver(ctx context.Context, id string) (domain.DeliveryResult, error) {
	payment, err := s.store.Get(ctx, id)
	if err != nil {
		return domain.DeliveryResult{}, err
	}
	if payment.EventAt == nil {
		return domain.DeliveryResult{}, fault.ErrConflict
	}
	return domain.DeliveryResult{Payment: payment, Delivery: s.sender.Deliver(ctx, *payment.EventAt, payment.Body)}, nil
}
