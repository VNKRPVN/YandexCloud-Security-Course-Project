package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"example.com/courseproject/internal/fault"
	"example.com/courseproject/internal/provider/domain"
	"example.com/courseproject/internal/webhook"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

func (s *Store) Register(ctx context.Context, input webhook.PaymentRequest) (bool, error) {
	result, err := s.pool.Exec(ctx, `INSERT INTO payments(id,order_id,amount_rub) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`,
		input.PaymentID, input.OrderID, input.Amount)
	if err != nil {
		return false, err
	}
	if result.RowsAffected() == 1 {
		return true, nil
	}
	payment, err := s.Get(ctx, input.PaymentID)
	if errors.Is(err, fault.ErrNotFound) {
		return false, fault.ErrConflict
	}
	if err != nil {
		return false, err
	}
	if payment.OrderID != input.OrderID || payment.Amount != input.Amount {
		return false, fault.ErrConflict
	}
	return false, nil
}

const readPayment = `SELECT id::text,order_id::text,amount_rub,status,event_id::text,event_created_at,event_body
FROM payments WHERE id=$1`

func scanPayment(row pgx.Row) (domain.Payment, error) {
	var payment domain.Payment
	err := row.Scan(&payment.ID, &payment.OrderID, &payment.Amount, &payment.Status, &payment.EventID, &payment.EventAt, &payment.Body)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Payment{}, fault.ErrNotFound
	}
	return payment, err
}

func (s *Store) Get(ctx context.Context, id string) (domain.Payment, error) {
	return scanPayment(s.pool.QueryRow(ctx, readPayment, id))
}

func (s *Store) Confirm(ctx context.Context, id string, at time.Time) (domain.Payment, error) {
	var payment domain.Payment
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var err error
		payment, err = scanPayment(tx.QueryRow(ctx, readPayment+" FOR UPDATE", id))
		if err != nil {
			return err
		}
		if payment.EventID != nil {
			return nil
		}
		event := webhook.Event{ID: uuid.NewString(), Type: webhook.Succeeded,
			OrderID: payment.OrderID, PaymentID: payment.ID, Amount: payment.Amount}
		body, err := json.Marshal(event)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE payments SET status='SUCCEEDED',event_id=$2,event_created_at=$3,event_body=$4 WHERE id=$1`,
			id, event.ID, at, body)
		if err != nil {
			return err
		}
		payment.Status = "SUCCEEDED"
		payment.EventID = &event.ID
		payment.EventAt = &at
		payment.Body = body
		return nil
	})
	return payment, err
}
