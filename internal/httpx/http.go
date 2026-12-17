package httpx

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"example.com/courseproject/internal/fault"
	"github.com/google/uuid"
)

const BodyLimit = 16 * 1024

type contextKey struct{}

type problem struct {
	Error     string `json:"error"`
	RequestID string `json:"request_id"`
}

type Handler struct {
	mux    *http.ServeMux
	logger *slog.Logger
}

func NewHandler(logger *slog.Logger) *Handler {
	return &Handler{mux: http.NewServeMux(), logger: logger}
}

func (h *Handler) Handle(pattern string, handler http.HandlerFunc) {
	h.mux.HandleFunc(pattern, handler)
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := uuid.NewString()
	w.Header().Set("X-Request-ID", id)
	r = r.WithContext(context.WithValue(r.Context(), contextKey{}, id))
	start := time.Now()
	out := &responseWriter{ResponseWriter: w, status: http.StatusOK}
	_, pattern := h.mux.Handler(r)
	if pattern == "" {
		Error(out, r, http.StatusNotFound, "not_found")
	} else {
		h.mux.ServeHTTP(out, r)
	}
	h.logger.InfoContext(r.Context(), "http_request",
		"request_id", id, "route", pattern, "status", out.status,
		"duration_ms", time.Since(start).Milliseconds())
}

type responseWriter struct {
	http.ResponseWriter
	status int
}

func (w *responseWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func RequestID(r *http.Request) string {
	id, _ := r.Context().Value(contextKey{}).(string)
	return id
}

func JSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func Error(w http.ResponseWriter, r *http.Request, status int, code string) {
	JSON(w, status, problem{Error: code, RequestID: RequestID(r)})
}

func Failure(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, fault.ErrInvalid):
		Error(w, r, http.StatusBadRequest, "invalid_request")
	case errors.Is(err, fault.ErrNotFound):
		Error(w, r, http.StatusNotFound, "not_found")
	case errors.Is(err, fault.ErrConflict):
		Error(w, r, http.StatusConflict, "conflict")
	case errors.Is(err, fault.ErrProviderError):
		Error(w, r, http.StatusBadGateway, "provider_error")
	case errors.Is(err, fault.ErrProviderUnavailable):
		Error(w, r, http.StatusServiceUnavailable, "provider_unavailable")
	default:
		Error(w, r, http.StatusServiceUnavailable, "temporarily_unavailable")
	}
}

func RequireToken(allowed, other string, handler http.HandlerFunc) http.HandlerFunc {
	expected := sha256.Sum256([]byte(allowed))
	different := sha256.Sum256([]byte(other))
	return func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Values("Authorization")
		if len(auth) == 1 {
			scheme, token, ok := strings.Cut(auth[0], " ")
			if ok && strings.EqualFold(scheme, "Bearer") && token != "" {
				actual := sha256.Sum256([]byte(token))
				switch {
				case subtle.ConstantTimeCompare(actual[:], expected[:]) == 1:
					handler(w, r)
					return
				case other != "" && subtle.ConstantTimeCompare(actual[:], different[:]) == 1:
					Error(w, r, http.StatusForbidden, "forbidden")
					return
				}
			}
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		Error(w, r, http.StatusUnauthorized, "unauthorized")
	}
}

func ReadJSON(r *http.Request) ([]byte, int, string) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return nil, http.StatusUnsupportedMediaType, "unsupported_media_type"
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, BodyLimit+1))
	switch {
	case err != nil:
		return nil, http.StatusBadRequest, "invalid_request"
	case len(body) > BodyLimit:
		return nil, http.StatusRequestEntityTooLarge, "payload_too_large"
	default:
		return body, 0, ""
	}
}

func DecodeObject(body []byte, dest any, fields ...string) error {
	decoder := json.NewDecoder(bytes.NewReader(body))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return fault.ErrInvalid
	}
	keys := make(map[string]bool, len(fields))
	for _, field := range fields {
		keys[field] = false
	}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return fault.ErrInvalid
		}
		key, ok := token.(string)
		seen, found := keys[key]
		if !ok || !found || seen {
			return fault.ErrInvalid
		}
		keys[key] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil || bytes.Equal(value, []byte("null")) {
			return fault.ErrInvalid
		}
	}
	for _, seen := range keys {
		if !seen {
			return fault.ErrInvalid
		}
	}
	if err := json.Unmarshal(body, dest); err != nil {
		return fault.ErrInvalid
	}
	return nil
}

func EmptyBody(r *http.Request) bool {
	_, err := io.CopyN(io.Discard, r.Body, 1)
	return errors.Is(err, io.EOF)
}

func UUID4(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.Version() == 4 && id.Variant() == uuid.RFC4122 && id.String() == value
}

func ValidAmount(amount int64) bool {
	return amount >= 1 && amount <= 1_000_000
}

func Client(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}
