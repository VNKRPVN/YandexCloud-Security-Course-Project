package demo_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"example.com/courseproject/internal/demo"
)

func TestAnalysisReturnsAfterOrdinaryServerWriteTimeout(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	analyzer := &demo.Analyzer{
		Read: func(context.Context) ([]demo.Record, error) { return []demo.Record{{RequestID: id}}, nil },
		Model: fakeModel(func(context.Context, string, []demo.Record) (demo.Answer, error) {
			time.Sleep(150 * time.Millisecond)
			return demo.Answer{Summary: "Ответ получен", RequestIDs: []string{id}}, nil
		}),
	}
	server := httptest.NewUnstartedServer(demo.Web(nil, analyzer, fstest.MapFS{}))
	server.Config.WriteTimeout = 30 * time.Millisecond
	server.Start()
	t.Cleanup(server.Close)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/api/analysis", strings.NewReader(`{"question":"Почему?"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatalf("analysis response lost: %v", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("analysis HTTP %d", res.StatusCode)
	}
}
