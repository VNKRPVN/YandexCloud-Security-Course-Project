package webhook_test

import (
	"testing"
	"time"

	"example.com/courseproject/internal/webhook"
)

func TestSignedTimestampBoundaries(t *testing.T) {
	key := []byte("a fake key for an isolated verification test")
	body := []byte(`{"type":"payment.succeeded"}`)
	const stamp = "1796896800"
	base := time.Unix(1796896800, 0)
	signature := webhook.Sign(key, stamp, body)
	for _, tc := range []struct {
		name   string
		age    time.Duration
		reason string
	}{
		{"fresh", time.Second, ""},
		{"old boundary", 20 * time.Second, ""},
		{"old", 21 * time.Second, "expired"},
		{"now boundary", 0, ""},
		{"future", -time.Second, "timestamp_in_future"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at, reason := webhook.Verify(key, []string{stamp}, []string{signature}, body, base.Add(tc.age), nil)
			if reason != tc.reason || (reason == "" && !at.Equal(base)) {
				t.Fatalf("verification reason = %q, timestamp = %s", reason, at)
			}
		})
	}
	if _, reason := webhook.Verify(key, []string{stamp}, []string{signature}, []byte("{}"), base, nil); reason != "invalid_signature" {
		t.Fatalf("integrity result = %q", reason)
	}
	if _, reason := webhook.Verify(key, []string{stamp, stamp}, []string{signature}, body, base, nil); reason != "invalid_timestamp_header" {
		t.Fatalf("duplicate timestamp result = %q", reason)
	}
}
