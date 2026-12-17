package usecase

import (
	"context"
	"time"

	"example.com/courseproject/internal/shop/domain"
	"example.com/courseproject/internal/webhook"
)

type Orders interface {
	CreateOrder(context.Context, string, int64) (domain.Order, bool, error)
	GetOrder(context.Context, string) (domain.Order, error)
	PrepareRegistration(context.Context, string) (domain.Registration, error)
	MarkRegistered(context.Context, string) error
}

type Store interface {
	Orders
	Webhooks
}

type Registrar interface {
	Register(context.Context, webhook.PaymentRequest) (bool, error)
}

type Service struct {
	orders   Orders
	webhooks Webhooks
	provider Registrar
	key      []byte
	now      func() time.Time
}

func New(store Store, provider Registrar, key []byte, now func() time.Time) *Service {
	return &Service{orders: store, webhooks: store, provider: provider, key: key, now: now}
}

func (s *Service) CreateOrder(ctx context.Context, key string, amount int64) (domain.Order, bool, error) {
	return s.orders.CreateOrder(ctx, key, amount)
}

func (s *Service) GetOrder(ctx context.Context, id string) (domain.Order, error) {
	return s.orders.GetOrder(ctx, id)
}

func (s *Service) RegisterPayment(ctx context.Context, orderID string) (webhook.PaymentID, bool, error) {
	reg, err := s.orders.PrepareRegistration(ctx, orderID)
	if err != nil {
		return webhook.PaymentID{}, false, err
	}
	id := webhook.PaymentID{ID: reg.Payment.PaymentID}
	if reg.Registered {
		return id, false, nil
	}
	created, err := s.provider.Register(ctx, reg.Payment)
	if err != nil {
		return webhook.PaymentID{}, false, err
	}
	if err := s.orders.MarkRegistered(ctx, id.ID); err != nil {
		return webhook.PaymentID{}, false, err
	}
	return id, created, nil
}
