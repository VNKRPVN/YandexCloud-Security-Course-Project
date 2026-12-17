package domain

import "time"

type Payment struct {
	ID      string     `json:"payment_id"`
	OrderID string     `json:"-"`
	Amount  int64      `json:"-"`
	Status  string     `json:"status"`
	EventID *string    `json:"event_id"`
	EventAt *time.Time `json:"-"`
	Body    []byte     `json:"-"`
}

type Delivery struct {
	Outcome    string  `json:"outcome"`
	HTTPStatus *int    `json:"http_status"`
	RequestID  *string `json:"request_id"`
}

type DeliveryResult struct {
	Payment
	Delivery Delivery `json:"delivery"`
}
