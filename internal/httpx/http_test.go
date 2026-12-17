package httpx_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/courseproject/internal/fault"
	"example.com/courseproject/internal/httpx"
)

func TestInputLimitsAndStrictObject(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		valid      bool
	}{
		{"object", `{"amount_rub":12}`, true},
		{"array", `[]`, false},
		{"unknown case", `{"Amount_Rub":12}`, false},
		{"null", `{"amount_rub":null}`, false},
		{"duplicate", `{"amount_rub":12,"amount_rub":13}`, false},
		{"omitted", `{}`, false},
		{"wrong type", `{"amount_rub":"12"}`, false},
		{"broken value", `{"amount_rub":`, false},
		{"trailing", `{"amount_rub":12}{}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var dst struct {
				Amount int64 `json:"amount_rub"`
			}
			if err := httpx.DecodeObject([]byte(tc.body), &dst, "amount_rub"); (err == nil) != tc.valid {
				t.Fatalf("decode: %v", err)
			}
		})
	}
	for _, tc := range []struct {
		media  string
		reader io.Reader
		status int
	}{
		{"text/plain", strings.NewReader("{}"), 415},
		{"application/json", strings.NewReader(strings.Repeat("a", httpx.BodyLimit+1)), 413},
		{"application/json", brokenReader{}, 400},
	} {
		req := httptest.NewRequest(http.MethodPost, "/", tc.reader)
		req.Header.Set("Content-Type", tc.media)
		if _, status, _ := httpx.ReadJSON(req); status != tc.status {
			t.Fatalf("read status = %d, want %d", status, tc.status)
		}
	}
}

type brokenReader struct{}

func (brokenReader) Read([]byte) (int, error) { return 0, errors.New("test read failure") }

func TestHTTPLoggingOmitsPrivateRequestData(t *testing.T) {
	var log bytes.Buffer
	h := httpx.NewHandler(slog.New(slog.NewJSONHandler(&log, nil)))
	h.Handle("POST /orders/{id}", httpx.RequireToken("synthetic-allowed", "synthetic-other", func(w http.ResponseWriter, r *http.Request) {
		httpx.JSON(w, 200, map[string]string{"id": r.PathValue("id")})
	}))
	req := httptest.NewRequest(http.MethodPost, "/orders/example?query=synthetic-query", strings.NewReader("synthetic-body"))
	req.Header.Set("Authorization", "Bearer synthetic-allowed")
	req.Header.Set("Idempotency-Key", "synthetic-key")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 || !httpx.UUID4(w.Header().Get("X-Request-ID")) {
		t.Fatal("missing response or request ID")
	}
	output := log.String()
	if !strings.Contains(output, "POST /orders/{id}") {
		t.Fatal("log does not identify route template")
	}
	if strings.Contains(output, "synthetic-") {
		t.Fatal("private request data found in logs")
	}
	req = httptest.NewRequest(http.MethodPost, "/orders/example", nil)
	req.Header.Add("Authorization", "Bearer synthetic-allowed")
	req.Header.Add("Authorization", "Bearer synthetic-other")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 401 || w.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Fatal("accepted ambiguous authorization")
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/missing", nil))
	if w.Code != 404 {
		t.Fatal("missing route did not return 404")
	}
}

func TestFaultHTTPStatus(t *testing.T) {
	for cause, status := range map[error]int{
		fault.ErrInvalid: 400, fault.ErrNotFound: 404, fault.ErrConflict: 409, fault.ErrUnavailable: 503,
		fault.ErrProviderError: 502, fault.ErrProviderUnavailable: 503,
	} {
		w := httptest.NewRecorder()
		httpx.Failure(w, httptest.NewRequest(http.MethodGet, "/", nil), cause)
		if w.Code != status {
			t.Fatalf("%v mapped to %d, want %d", cause, w.Code, status)
		}
	}
}
