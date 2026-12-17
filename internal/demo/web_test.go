package demo_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"example.com/courseproject/internal/demo"
)

type fakeModel func(context.Context, string, []demo.Record) (demo.Answer, error)

func (f fakeModel) Explain(ctx context.Context, q string, records []demo.Record) (demo.Answer, error) {
	return f(ctx, q, records)
}

func TestAnalyzerReportsEmptyEvidence(t *testing.T) {
	history := filepath.Join(t.TempDir(), "history.jsonl")
	a := demo.Analyzer{
		Read: func(context.Context) ([]demo.Record, error) { return nil, nil },
		Model: fakeModel(func(context.Context, string, []demo.Record) (demo.Answer, error) {
			t.Fatal("model called for empty journal")
			return demo.Answer{}, nil
		}),
		History: history,
	}
	got, err := a.Analyze(t.Context(), "Почему были отказы?")
	if err != nil || got.Answer.Summary == "" || len(got.Records) != 0 {
		t.Fatalf("analysis=%+v err=%v", got, err)
	}
	raw, err := os.ReadFile(history)
	if err != nil || !strings.Contains(string(raw), "no_data") {
		t.Fatal("empty analysis was not recorded")
	}
}

func TestWebServesBothPagesAndRejectsForeignOrigin(t *testing.T) {
	pages := fstest.MapFS{"index.html": {Data: []byte("scenarios page")}, "analysis.html": {Data: []byte("analysis page")}}
	router := demo.Web(nil, nil, pages)
	for path, want := range map[string]string{"/": "scenarios page", "/analysis.html": "analysis page"} {
		res := httptest.NewRecorder()
		router.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "http://127.0.0.1"+path, nil))
		if res.Code != 200 || !strings.Contains(res.Body.String(), want) {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body.String())
		}
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/api/step", io.NopCloser(strings.NewReader("{}")))
	req.Header.Set("Origin", "https://unrelated.invalid")
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	router.ServeHTTP(res, req)
	if res.Code != 403 {
		t.Fatalf("foreign origin returned %d", res.Code)
	}
}
