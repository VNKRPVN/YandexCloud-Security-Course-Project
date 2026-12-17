package providerclient

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"example.com/courseproject/internal/demotrace"
	"example.com/courseproject/internal/fault"
	"example.com/courseproject/internal/httpx"
	"example.com/courseproject/internal/webhook"
)

type Client struct {
	base, token string
	client      *http.Client
}

func New(base, token string, client *http.Client) *Client {
	return &Client{base: strings.TrimRight(base, "/"), token: token, client: client}
}

func (c *Client) Register(ctx context.Context, input webhook.PaymentRequest) (bool, error) {
	body, err := json.Marshal(input)
	if err != nil {
		return false, fault.ErrProviderError
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/payments", bytes.NewReader(body))
	if err != nil {
		return false, fault.ErrProviderError
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	demotrace.Forward(ctx, req)
	res, err := c.client.Do(req)
	if err != nil {
		return false, fault.ErrProviderUnavailable
	}
	defer func() { _ = res.Body.Close() }()
	switch {
	case res.StatusCode == http.StatusConflict:
		return false, fault.ErrConflict
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusRequestTimeout || res.StatusCode >= 500:
		return false, fault.ErrProviderUnavailable
	case res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated:
		return false, fault.ErrProviderError
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, httpx.BodyLimit+1))
	if err != nil || len(raw) > httpx.BodyLimit {
		return false, fault.ErrProviderError
	}
	var got webhook.PaymentID
	if err := httpx.DecodeObject(raw, &got, "payment_id"); err != nil || got.ID != input.PaymentID {
		return false, fault.ErrProviderError
	}
	return res.StatusCode == http.StatusCreated, nil
}
