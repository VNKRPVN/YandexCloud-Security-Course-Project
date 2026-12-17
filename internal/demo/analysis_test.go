package demo_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"example.com/courseproject/internal/demo"
)

func TestAnalyzerChecksEvidenceAndKeepsOnlyRunMetadata(t *testing.T) {
	const requestID = "11111111-1111-4111-8111-111111111111"
	const secret = "test-secret-keep-local"
	const question = "Можно ли однозначно определить причину?"
	for _, tc := range []struct {
		name, input, reference, status string
		wantError, calls               bool
	}{
		{"valid evidence", question, requestID, "completed", false, true},
		{"unknown reference", question, "unknown", "invalid_answer", true, true},
		{"secret in question", secret, requestID, "invalid_input", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			history := filepath.Join(t.TempDir(), "logs", "analysis.jsonl")
			calls := false
			a := demo.Analyzer{
				Read: func(context.Context) ([]demo.Record, error) {
					return []demo.Record{{RequestID: requestID, Reason: "invalid_signature"}}, nil
				},
				Model: fakeModel(func(_ context.Context, q string, records []demo.Record) (demo.Answer, error) {
					calls = true
					if q != question || len(records) != 1 || records[0].RequestID != requestID || records[0].Reason != "invalid_signature" {
						t.Fatalf("wrong evidence: %q %v", q, records)
					}
					return demo.Answer{Summary: "Причина неоднозначна", Recommendations: []string{"Сверить настройки отправителя"}, RequestIDs: []string{tc.reference}}, nil
				}),
				History: history,
				Secrets: []string{secret},
			}
			result, err := a.Analyze(t.Context(), tc.input)
			if (err != nil) != tc.wantError || calls != tc.calls || (result.Answer.Summary != "") == tc.wantError {
				t.Fatalf("result=%+v calls=%v err=%v", result, calls, err)
			}
			logs, err := os.ReadFile(history)
			if err != nil || !strings.Contains(string(logs), tc.status) || strings.Contains(string(logs), tc.input) || strings.Contains(string(logs), "Причина неоднозначна") {
				t.Fatalf("unexpected history: %s, %v", logs, err)
			}
		})
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAliceUsesLocalRowNumbersInsteadOfRequestIDs(t *testing.T) {
	const requestID = "11111111-1111-4111-8111-111111111111"
	for _, tc := range []struct {
		name, refs string
		wantError  bool
	}{
		{"valid reference", "[1]", false},
		{"reference outside sample", "[2]", true},
		{"duplicate references", "[1,1]", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := roundTrip(func(r *http.Request) (*http.Response, error) {
				var body struct {
					Model string
					Input string
					Text  struct {
						Format struct {
							Type   string
							Strict bool
							Schema json.RawMessage
						}
					}
				}
				if r.Method != http.MethodPost || r.URL.String() != "https://ai.api.cloud.yandex.net/v1/responses" ||
					r.Header.Get("Authorization") != "Api-Key fixture-key" || json.NewDecoder(r.Body).Decode(&body) != nil ||
					body.Model != "gpt://fixture-folder/aliceai-llm" || body.Text.Format.Type != "json_schema" || !body.Text.Format.Strict || !strings.Contains(string(body.Text.Format.Schema), `"enum":[1]`) {
					t.Fatal("unexpected AI Studio request")
				}
				if strings.Contains(body.Input, requestID) || !strings.Contains(body.Input, `"reference":1`) ||
					!strings.Contains(body.Input, "строка 1") || !strings.Contains(body.Input, "expired") {
					t.Fatal("evidence did not use a local row number")
				}
				output := `{"summary":"Проверка","references":` + tc.refs + `}`
				payload := `{"output":[{"content":[{"type":"output_text","text":` + string(mustEncodeString(t, output)) + `}]}]}`
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
			})
			client := demo.NewAlice("fixture-key", "fixture-folder", &http.Client{Transport: transport})
			answer, err := client.Explain(t.Context(), "Почему "+requestID+"?", []demo.Record{{RequestID: requestID, Reason: "expired"}})
			if tc.wantError {
				if err == nil {
					t.Fatal("accepted an invalid reference")
				}
				return
			}
			if err != nil || len(answer.RequestIDs) != 1 || answer.RequestIDs[0] != requestID {
				t.Fatalf("answer=%+v err=%v", answer, err)
			}
		})
	}
}

func mustEncodeString(t *testing.T, value string) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
