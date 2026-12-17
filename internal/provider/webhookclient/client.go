package webhookclient

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	"example.com/courseproject/internal/demotrace"
	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/provider/domain"
	"example.com/courseproject/internal/webhook"
)

type Sender struct {
	url    string
	key    []byte
	client *http.Client
}

func New(url string, key []byte, client *http.Client) *Sender {
	return &Sender{url: url, key: key, client: client}
}

func (s *Sender) Deliver(ctx context.Context, at time.Time, body []byte) domain.Delivery {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return domain.Delivery{Outcome: "receiver_error"}
	}
	stamp := strconv.FormatInt(at.Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Timestamp", stamp)
	req.Header.Set("X-Webhook-Signature", webhook.Sign(s.key, stamp, body))
	demotrace.Forward(ctx, req)
	if demotrace.Enabled(ctx) {
		demotrace.Record(ctx, demotrace.Exchange{Method: http.MethodPost, Path: "/v1/webhooks/payments", Request: demotrace.Webhook(body, []string{stamp})})
	}
	res, err := s.client.Do(req)
	if err != nil {
		return domain.Delivery{Outcome: "transport_error"}
	}
	defer func() { _ = res.Body.Close() }()
	status := res.StatusCode
	result := domain.Delivery{HTTPStatus: &status, Outcome: "receiver_error"}
	var response struct {
		Result    string `json:"result"`
		Error     string `json:"error"`
		RequestID string `json:"request_id"`
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, httpx.BodyLimit+1))
	if err != nil || len(raw) > httpx.BodyLimit {
		return result
	}
	if err := json.Unmarshal(raw, &response); err != nil || !httpx.UUID4(response.RequestID) {
		return result
	}
	switch {
	case status == http.StatusOK && (response.Result == "processed" || response.Result == "duplicate"):
		result.Outcome = response.Result
	case status >= 400 && status < 500 && response.Error != "":
		result.Outcome = "rejected"
	case status >= 500 && response.Error != "":
		result.Outcome = "receiver_unavailable"
	default:
		return result
	}
	result.RequestID = &response.RequestID
	return result
}
