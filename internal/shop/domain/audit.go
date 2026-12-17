package domain

import "time"

const (
	Processed = "processed"
	Duplicate = "duplicate"
	Rejected  = "rejected"
)

type Audit struct {
	RequestID  string    `json:"request_id"`
	ReceivedAt time.Time `json:"received_at"`
	Outcome    string    `json:"outcome"`
	Reason     string    `json:"reason_code"`
	EventID    *string   `json:"event_id"`
	OrderID    *string   `json:"order_id"`
	PaymentID  *string   `json:"payment_id"`
}

type WebhookInput struct {
	RequestID  string
	Body       []byte
	Timestamps []string
	Signatures []string
	Rejection  string
}
