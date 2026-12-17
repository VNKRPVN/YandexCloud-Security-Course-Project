package demo

import (
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"time"

	"example.com/courseproject/internal/httpx"
)

type command struct {
	Scenario string `json:"scenario"`
	Action   string `json:"action"`
	State    State  `json:"state"`
}

type report struct {
	State  State   `json:"state"`
	Traces []Trace `json:"traces"`
	Error  string  `json:"error,omitempty"`
}

func Web(client *Client, analyzer *Analyzer, pages fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/step", func(w http.ResponseWriter, r *http.Request) {
		var input command
		if !readCommand(w, r, &input) {
			return
		}
		trace, err := client.Step(r.Context(), input.Action, input.Scenario, &input.State)
		out := report{State: input.State}
		if trace.Action != "" {
			out.Traces = []Trace{trace}
		}
		writeReport(w, out, err)
	})
	mux.HandleFunc("POST /api/run", func(w http.ResponseWriter, r *http.Request) {
		var input command
		if !readCommand(w, r, &input) {
			return
		}
		out := report{State: State{Amount: input.State.Amount}}
		err := client.Run(r.Context(), input.Scenario, &out.State, nil, func(t Trace) { out.Traces = append(out.Traces, t) })
		writeReport(w, out, err)
	})
	mux.HandleFunc("GET /api/audit", func(w http.ResponseWriter, r *http.Request) {
		records, err := client.Rejections(r.Context())
		if err != nil {
			httpx.JSON(w, 502, map[string]string{"error": err.Error()})
			return
		}
		httpx.JSON(w, 200, records)
	})
	mux.HandleFunc("POST /api/analysis", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Question string `json:"question"`
		}
		if !readCommand(w, r, &input) {
			return
		}
		// Reading the audit and calling Alice can outlast the shared HTTP write timeout.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(40 * time.Second))
		result, err := analyzer.Analyze(r.Context(), input.Question)
		if err != nil {
			httpx.JSON(w, 422, struct {
				Result Analysis `json:"result"`
				Error  string   `json:"error"`
			}{result, err.Error()})
			return
		}
		httpx.JSON(w, 200, result)
	})
	mux.Handle("GET /", http.FileServerFS(pages))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if !localHost(r.Host) || foreignOrigin(r) {
			httpx.JSON(w, 403, map[string]string{"error": "локальный запрос обязателен"})
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func localHost(value string) bool {
	host, _, err := net.SplitHostPort(value)
	if err != nil {
		host = value
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func foreignOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	return origin != "" && origin != "http://"+r.Host
}

func readCommand(w http.ResponseWriter, r *http.Request, input any) bool {
	body, status, _ := httpx.ReadJSON(r)
	if status == 0 && json.Unmarshal(body, input) == nil {
		return true
	}
	if status == 0 {
		status = 400
	}
	httpx.JSON(w, status, map[string]string{"error": "некорректная команда демостенда"})
	return false
}

func writeReport(w http.ResponseWriter, out report, err error) {
	status := 200
	if err != nil {
		status = 422
		out.Error = err.Error()
	}
	httpx.JSON(w, status, out)
}
