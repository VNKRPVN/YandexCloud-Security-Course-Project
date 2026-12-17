package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"time"

	"example.com/courseproject/internal/shop/domain"
	"example.com/courseproject/internal/webhook"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type executor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func insertAudit(ctx context.Context, db executor, audit domain.Audit) error {
	_, err := db.Exec(ctx, `INSERT INTO webhook_audit(id,request_id,received_at,outcome,reason_code,event_id,order_id,payment_id)
	VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, uuid.NewString(), audit.RequestID, audit.ReceivedAt, audit.Outcome,
		audit.Reason, audit.EventID, audit.OrderID, audit.PaymentID)
	return err
}

func (s *Store) RecordAudit(ctx context.Context, audit domain.Audit) error {
	return insertAudit(ctx, s.pool, audit)
}

func (s *Store) ApplyWebhook(ctx context.Context, event webhook.Event, created time.Time, hash [sha256.Size]byte, audit domain.Audit) (domain.Audit, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Serialize the event identity before deciding duplicates, including conflicts across orders.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, event.ID); err != nil {
			return err
		}
		var previous []byte
		err := tx.QueryRow(ctx, `SELECT body_sha256 FROM processed_webhook_events WHERE event_id=$1`, event.ID).Scan(&previous)
		switch {
		case err == nil && bytes.Equal(previous, hash[:]):
			audit.Outcome, audit.Reason = domain.Duplicate, "duplicate"
		case err == nil:
			audit.Reason = "event_id_conflict"
		case errors.Is(err, pgx.ErrNoRows):
			if err := applyNewEvent(ctx, tx, event, created, hash, &audit); err != nil {
				return err
			}
		default:
			return err
		}
		return insertAudit(ctx, tx, audit)
	})
	return audit, err
}

func applyNewEvent(ctx context.Context, tx pgx.Tx, event webhook.Event, created time.Time, hash [sha256.Size]byte, audit *domain.Audit) error {
	if event.Type != webhook.Succeeded {
		audit.Reason = "unsupported_event_type"
		return nil
	}
	var amount int64
	var status string
	err := tx.QueryRow(ctx, `SELECT amount_rub,status FROM orders WHERE id=$1 FOR UPDATE`, event.OrderID).Scan(&amount, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		audit.Reason = "unknown_order"
		return nil
	}
	if err != nil {
		return err
	}
	var paymentOrder string
	err = tx.QueryRow(ctx, `SELECT order_id::text FROM payment_attempts WHERE id=$1`, event.PaymentID).Scan(&paymentOrder)
	if errors.Is(err, pgx.ErrNoRows) {
		audit.Reason = "unknown_payment"
		return nil
	}
	if err != nil {
		return err
	}
	switch {
	case paymentOrder != event.OrderID:
		audit.Reason = "payment_order_mismatch"
	case amount != event.Amount:
		audit.Reason = "amount_mismatch"
	case status == "PAID":
		audit.Reason = "payment_already_processed"
	default:
		if _, err := tx.Exec(ctx, `INSERT INTO processed_webhook_events(event_id,payment_id,body_sha256,event_created_at,processed_at)
			VALUES($1,$2,$3,$4,$5)`, event.ID, event.PaymentID, hash[:], created, audit.ReceivedAt); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET status='PAID',paid_at=$2 WHERE id=$1`, event.OrderID, audit.ReceivedAt); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE payment_attempts SET registered_at=COALESCE(registered_at,$2) WHERE id=$1`,
			event.PaymentID, audit.ReceivedAt); err != nil {
			return err
		}
		audit.Outcome, audit.Reason = domain.Processed, "accepted"
	}
	return nil
}

func (s *Store) ListAudit(ctx context.Context, limit int) ([]domain.Audit, error) {
	rows, err := s.pool.Query(ctx, `SELECT request_id::text,received_at,outcome,reason_code,event_id::text,order_id::text,payment_id::text
	FROM webhook_audit ORDER BY received_at DESC,id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	audits := make([]domain.Audit, 0, limit)
	for rows.Next() {
		var audit domain.Audit
		if err := rows.Scan(&audit.RequestID, &audit.ReceivedAt, &audit.Outcome, &audit.Reason,
			&audit.EventID, &audit.OrderID, &audit.PaymentID); err != nil {
			return nil, err
		}
		audit.ReceivedAt = audit.ReceivedAt.UTC()
		audits = append(audits, audit)
	}
	return audits, rows.Err()
}
