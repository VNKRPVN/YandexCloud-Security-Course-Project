package postgres

import (
	"context"
	"errors"

	"example.com/courseproject/internal/fault"
	"example.com/courseproject/internal/shop/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (s *Store) PrepareRegistration(ctx context.Context, id string) (domain.Registration, error) {
	var reg domain.Registration
	reg.Payment.OrderID = id
	err := s.pool.QueryRow(ctx, `INSERT INTO payment_attempts(id,order_id)
	SELECT $1, id FROM orders WHERE id=$2
	ON CONFLICT(order_id) DO NOTHING RETURNING id::text`, uuid.NewString(), id).Scan(&reg.Payment.PaymentID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return reg, err
	}
	err = s.pool.QueryRow(ctx, `SELECT p.id::text,o.amount_rub,p.registered_at IS NOT NULL
	FROM orders o JOIN payment_attempts p ON p.order_id=o.id WHERE o.id=$1`, id).
		Scan(&reg.Payment.PaymentID, &reg.Payment.Amount, &reg.Registered)
	if errors.Is(err, pgx.ErrNoRows) {
		return reg, fault.ErrNotFound
	}
	return reg, err
}

func (s *Store) MarkRegistered(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `UPDATE payment_attempts SET registered_at=COALESCE(registered_at,now()) WHERE id=$1`, id)
	return err
}
