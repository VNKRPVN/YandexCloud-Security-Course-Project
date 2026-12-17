package domain

import "example.com/courseproject/internal/webhook"

type Registration struct {
	Payment    webhook.PaymentRequest
	Registered bool
}
