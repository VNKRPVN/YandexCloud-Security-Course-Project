// Package demotrace carries bounded, opt-in diagnostic records for the local stand.
package demotrace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/webhook"
)

const Header = "X-Demo-Exchange"
const Route = "/v1/admin/demo-exchanges/"
const capacity = 128

type Message struct {
	Body        json.RawMessage `json:"body,omitempty"`
	Fingerprint string          `json:"fingerprint,omitempty"`
	Timestamp   *int64          `json:"timestamp,omitempty"`
}

type Exchange struct {
	HMACTags        *webhook.TagComparison `json:"hmac_tags,omitempty"`
	RequestHeaders  map[string]string      `json:"request_headers,omitempty"`
	ResponseHeaders map[string]string      `json:"response_headers,omitempty"`
	Method          string                 `json:"method,omitempty"`
	Path            string                 `json:"path,omitempty"`
	Status          int                    `json:"status,omitempty"`
	RequestID       string                 `json:"request_id,omitempty"`
	Request         *Message               `json:"request,omitempty"`
	Response        json.RawMessage        `json:"response,omitempty"`
	CheckedAt       *time.Time             `json:"checked_at,omitempty"`
	AgeMillis       *int64                 `json:"age_ms,omitempty"`
	MaxAgeSeconds   int64                  `json:"max_age_seconds,omitempty"`
	Reason          string                 `json:"reason,omitempty"`
	Checks          []Check                `json:"checks,omitempty"`
}

type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

type store struct {
	showHMACTags bool
	mu           sync.Mutex
	records      map[string]Exchange
	order        [capacity]string
	next         int
}

type contextKey struct{}

type attempt struct {
	id    string
	store *store
}

func Wrap(next http.Handler, reader, other string, showHMACTags bool) http.Handler {
	s := &store{showHMACTags: showHMACTags, records: make(map[string]Exchange)}
	diagnostics := http.NewServeMux()
	diagnostics.HandleFunc("GET "+Route+"{id}", httpx.RequireToken(reader, other, func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		s.mu.Lock()
		record, found := s.records[id]
		s.mu.Unlock()
		if !found {
			httpx.Error(w, r, http.StatusNotFound, "not_found")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		httpx.JSON(w, http.StatusOK, record)
	}))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := diagnostics.Handler(r); pattern != "" {
			diagnostics.ServeHTTP(w, r)
			return
		}
		ids := r.Header.Values(Header)
		if len(ids) == 1 && httpx.UUID4(ids[0]) {
			r = r.WithContext(context.WithValue(r.Context(), contextKey{}, attempt{ids[0], s}))
		}
		next.ServeHTTP(w, r)
	})
}

func Enabled(ctx context.Context) bool {
	_, ok := ctx.Value(contextKey{}).(attempt)
	return ok
}

func ShowHMACTags(ctx context.Context) bool {
	a, ok := ctx.Value(contextKey{}).(attempt)
	return ok && a.store.showHMACTags
}

func Forward(ctx context.Context, r *http.Request) {
	if a, ok := ctx.Value(contextKey{}).(attempt); ok {
		r.Header.Set(Header, a.id)
	}
}

func Record(ctx context.Context, exchange Exchange) {
	a, ok := ctx.Value(contextKey{}).(attempt)
	if !ok {
		return
	}
	s := a.store
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, found := s.records[a.id]; !found {
		delete(s.records, s.order[s.next])
		s.order[s.next] = a.id
		s.next = (s.next + 1) % len(s.order)
	}
	s.records[a.id] = exchange
}

// JSON is used only with typed fields already intended for the teaching UI.
func JSON(value any) json.RawMessage {
	raw, _ := json.Marshal(value)
	return raw
}

// Webhook projects a known event shape and fingerprints the exact received bytes.
func Webhook(body []byte, stamps []string) *Message {
	result := &Message{Timestamp: timestamp(stamps)}
	if len(body) == 0 {
		return result
	}
	hash := sha256.Sum256(body)
	result.Fingerprint = hex.EncodeToString(hash[:])
	var event webhook.Event
	if httpx.DecodeObject(body, &event, "event_id", "type", "order_id", "payment_id", "amount_rub") == nil &&
		event.Type == webhook.Succeeded && httpx.UUID4(event.ID) && httpx.UUID4(event.OrderID) &&
		httpx.UUID4(event.PaymentID) && httpx.ValidAmount(event.Amount) {
		result.Body = JSON(event)
	}
	return result
}
