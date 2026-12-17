package domain

import "time"

type Order struct {
	ID        string     `json:"order_id"`
	Amount    int64      `json:"amount_rub"`
	Status    string     `json:"status"`
	PaymentID *string    `json:"payment_id"`
	PaidAt    *time.Time `json:"paid_at"`
}
