package httpx

import (
	"context"
	"net/http"
	"time"
)

func Health(ping func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), time.Second)
		defer cancel()
		if err := ping(ctx); err != nil {
			Error(w, r, http.StatusServiceUnavailable, "temporarily_unavailable")
			return
		}
		JSON(w, http.StatusOK, struct {
			Status string `json:"status"`
		}{"ok"})
	}
}
