package postgres

import (
	"context"
	"errors"

	"example.com/courseproject/internal/fault"
	"example.com/courseproject/internal/shop/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

const readOrder = `SELECT o.id::text, o.amount_rub, o.status, p.id::text, o.paid_at
	FROM orders o LEFT JOIN payment_attempts p ON p.order_id=o.id`

func scanOrder(row pgx.Row) (domain.Order, error) {
	var o domain.Order
	if err := row.Scan(&o.ID, &o.Amount, &o.Status, &o.PaymentID, &o.PaidAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Order{}, fault.ErrNotFound
		}
		return domain.Order{}, err
	}
	if o.PaidAt != nil {
		at := o.PaidAt.UTC()
		o.PaidAt = &at
	}
	return o, nil
}

func (s *Store) GetOrder(ctx context.Context, id string) (domain.Order, error) {
	return scanOrder(s.pool.QueryRow(ctx, readOrder+" WHERE o.id=$1", id))
}

func (s *Store) CreateOrder(ctx context.Context, key string, amount int64) (domain.Order, bool, error) {
	var o domain.Order
	err := s.pool.QueryRow(ctx, `INSERT INTO orders(id,create_request_id,amount_rub) VALUES($1,$2,$3)
	ON CONFLICT(create_request_id) DO NOTHING RETURNING id::text,amount_rub,status`,
		uuid.NewString(), key, amount).Scan(&o.ID, &o.Amount, &o.Status)
	if err == nil {
		return o, true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.Order{}, false, err
	}
	o, err = scanOrder(s.pool.QueryRow(ctx, readOrder+" WHERE o.create_request_id=$1", key))
	if err == nil && o.Amount != amount {
		return domain.Order{}, false, fault.ErrConflict
	}
	return o, false, err
}
