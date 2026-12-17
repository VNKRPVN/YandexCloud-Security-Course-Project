package demotrace

import (
	"mime"
	"net/http"
	"strconv"

	"example.com/courseproject/internal/httpx"
)

// Headers selects bounded diagnostic values and records only the presence of credentials.
func Headers(source http.Header) map[string]string {
	out := make(map[string]string)
	if raw := source.Get("Content-Type"); raw != "" {
		kind, _, _ := mime.ParseMediaType(raw)
		switch kind {
		case "application/json", "text/plain", "application/octet-stream":
			out["Content-Type"] = kind
		default:
			out["Content-Type"] = "[другой тип]"
		}
	}
	for _, key := range []string{"X-Request-ID", Header} {
		if value := source.Get(key); httpx.UUID4(value) {
			out[key] = value
		}
	}
	if stamp := timestamp(source.Values("X-Webhook-Timestamp")); stamp != nil {
		out["X-Webhook-Timestamp"] = strconv.FormatInt(*stamp, 10)
	}
	for _, key := range []string{"Authorization", "Idempotency-Key", "X-Webhook-Signature"} {
		if len(source.Values(key)) != 0 {
			out[key] = "[скрыто]"
		}
	}
	return out
}

// JSONHeaders includes the content type written by httpx.JSON.
func JSONHeaders(source http.Header) map[string]string {
	result := Headers(source)
	result["Content-Type"] = "application/json"
	return result
}

func timestamp(values []string) *int64 {
	if len(values) != 1 {
		return nil
	}
	value, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil || value < 0 || strconv.FormatInt(value, 10) != values[0] {
		return nil
	}
	return &value
}
