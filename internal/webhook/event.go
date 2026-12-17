package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
)

const (
	Succeeded = "payment.succeeded"
	MaxAge    = 20 * time.Second
)

type Event struct {
	ID        string `json:"event_id"`
	Type      string `json:"type"`
	OrderID   string `json:"order_id"`
	PaymentID string `json:"payment_id"`
	Amount    int64  `json:"amount_rub"`
}

type PaymentRequest struct {
	PaymentID string `json:"payment_id"`
	OrderID   string `json:"order_id"`
	Amount    int64  `json:"amount_rub"`
}

type PaymentID struct {
	ID string `json:"payment_id"`
}

type Result struct {
	Outcome   string `json:"result"`
	RequestID string `json:"request_id"`
}

func Sign(key []byte, timestamp string, body []byte) string {
	return hex.EncodeToString(mac(key, timestamp, body))
}

func mac(key []byte, timestamp string, body []byte) []byte {
	h := hmac.New(sha256.New, key)
	_, _ = h.Write([]byte(timestamp + "."))
	_, _ = h.Write(body)
	return h.Sum(nil)
}

type TagComparison struct {
	Received string `json:"received"`
	Computed string `json:"computed"`
	Match    bool   `json:"match"`
}

func Verify(key []byte, timestamps, signatures []string, body []byte, now time.Time, tags *TagComparison) (time.Time, string) {
	if len(timestamps) != 1 {
		return time.Time{}, "invalid_timestamp_header"
	}
	timestamp := timestamps[0]
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || seconds < 0 || strconv.FormatInt(seconds, 10) != timestamp {
		return time.Time{}, "invalid_timestamp_header"
	}
	if len(signatures) != 1 || len(signatures[0]) != sha256.Size*2 || signatures[0] != strings.ToLower(signatures[0]) {
		return time.Time{}, "invalid_signature"
	}
	tag, err := hex.DecodeString(signatures[0])
	if err != nil {
		return time.Time{}, "invalid_signature"
	}
	expected := mac(key, timestamp, body)
	matches := hmac.Equal(tag, expected)
	if tags != nil {
		*tags = TagComparison{Received: signatures[0], Computed: hex.EncodeToString(expected), Match: matches}
	}
	if !matches {
		return time.Time{}, "invalid_signature"
	}
	at := time.Unix(seconds, 0).UTC()
	switch {
	case at.Before(now.Add(-MaxAge)):
		return time.Time{}, "expired"
	case at.After(now):
		return time.Time{}, "timestamp_in_future"
	default:
		return at, ""
	}
}
