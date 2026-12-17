package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	shop "example.com/courseproject/internal/shop/domain"
	"github.com/google/uuid"
)

type Record struct {
	RequestID  string    `json:"request_id"`
	ReceivedAt time.Time `json:"received_at"`
	Reason     string    `json:"reason_code"`
}

type Answer struct {
	Summary         string   `json:"summary"`
	Recommendations []string `json:"recommendations"`
	RequestIDs      []string `json:"request_ids"`
}

type Analysis struct {
	RunID   string   `json:"run_id"`
	Answer  Answer   `json:"answer"`
	Records []Record `json:"records"`
}

type Model interface {
	Explain(context.Context, string, []Record) (Answer, error)
}

type Analyzer struct {
	Read    func(context.Context) ([]Record, error)
	Model   Model
	History string
	Secrets []string
}

func (c *Client) Rejections(ctx context.Context) ([]Record, error) {
	trace := Trace{}
	if err := c.send(ctx, step{service: "shop", method: http.MethodGet, path: "/v1/admin/webhook-audit?limit=100", token: auditEnv}, &trace); err != nil {
		return nil, err
	}
	if trace.Status != http.StatusOK {
		return nil, fmt.Errorf("журнал вернул HTTP %d", trace.Status)
	}
	var response struct {
		Items []shop.Audit `json:"items"`
	}
	if json.Unmarshal(trace.Response, &response) != nil {
		return nil, errors.New("некорректный ответ журнала")
	}
	records := make([]Record, 0, 20)
	for _, item := range response.Items {
		if item.Outcome != shop.Rejected {
			continue
		}
		records = append(records, Record{item.RequestID, item.ReceivedAt, item.Reason})
		if len(records) == 20 {
			break
		}
	}
	return records, nil
}

func (a *Analyzer) Analyze(ctx context.Context, question string) (Analysis, error) {
	question = strings.TrimSpace(question)
	result := Analysis{RunID: uuid.NewString(), Records: []Record{}}
	status := "invalid_input"
	var err error
	switch {
	case question == "" || len(question) > 1500 || containsSecret(question, a.Secrets):
		err = errors.New("введите вопрос об аудите до 1500 байт без секретов")
	default:
		status, err = a.explain(ctx, question, &result)
	}
	if historyErr := a.record(result, status); historyErr != nil {
		return result, historyErr
	}
	return result, err
}

func (a *Analyzer) explain(ctx context.Context, question string, result *Analysis) (string, error) {
	records, err := a.Read(ctx)
	if err != nil {
		return "audit_error", err
	}
	result.Records = append(result.Records, records...)
	if len(records) == 0 {
		result.Answer = Answer{"В выборке нет отклонённых уведомлений. Данных для вывода пока недостаточно.", []string{}, []string{}}
		return "no_data", nil
	}
	if a.Model == nil {
		return "not_configured", errors.New("для анализа заполните YANDEX_FOLDER_ID и YANDEX_API_KEY в локальном .env")
	}
	answer, err := a.Model.Explain(ctx, question, records)
	if errors.Is(err, errInvalidReferences) {
		return "invalid_answer", err
	}
	if err != nil {
		return "model_error", err
	}
	if !validAnswer(answer, records, a.Secrets) {
		return "invalid_answer", errInvalidReferences
	}
	result.Answer = answer
	return "completed", nil
}

func containsSecret(input string, secrets []string) bool {
	for _, secret := range secrets {
		if secret != "" && strings.Contains(input, secret) {
			return true
		}
	}
	return false
}

func validAnswer(answer Answer, records []Record, secrets []string) bool {
	if strings.TrimSpace(answer.Summary) == "" || len(answer.RequestIDs) == 0 ||
		len(answer.RequestIDs) > len(records) || containsSecret(answer.Summary, secrets) {
		return false
	}
	for _, tip := range answer.Recommendations {
		if containsSecret(tip, secrets) {
			return false
		}
	}
	valid := map[string]bool{}
	for _, r := range records {
		valid[r.RequestID] = true
	}
	for _, id := range answer.RequestIDs {
		if !valid[id] {
			return false
		}
		delete(valid, id)
	}
	return true
}

func (a *Analyzer) record(result Analysis, status string) error {
	if a.History == "" {
		return nil
	}
	info := struct {
		RunID      string    `json:"run_id"`
		At         time.Time `json:"at"`
		Status     string    `json:"status"`
		Records    int       `json:"records"`
		References []string  `json:"request_ids"`
	}{result.RunID, time.Now().UTC(), status, len(result.Records), result.Answer.RequestIDs}
	raw, err := json.Marshal(info)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.History), 0700); err != nil {
		return errors.New("не удалось подготовить историю анализа")
	}
	file, err := os.OpenFile(a.History, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return errors.New("не удалось открыть историю анализа")
	}
	defer func() { _ = file.Close() }()
	if _, err := file.Write(append(raw, '\n')); err != nil {
		return errors.New("не удалось сохранить сведения об анализе")
	}
	return nil
}

type Alice struct {
	key, folder string
	http        *http.Client
}

func NewAlice(key, folder string, client *http.Client) *Alice { return &Alice{key, folder, client} }

const aliceURL = "https://ai.api.cloud.yandex.net/v1/responses"

var errInvalidReferences = errors.New("ответ модели не прошёл проверку ссылок на журнал")

type aliceRecord struct {
	Reference  int       `json:"reference"`
	ReceivedAt time.Time `json:"received_at"`
	Reason     string    `json:"reason_code"`
}

func aliceEvidence(question string, records []Record) ([]byte, error) {
	rows := make([]aliceRecord, 0, len(records))
	replacements := make([]string, 0, 2*len(records))
	for i, record := range records {
		number := i + 1
		rows = append(rows, aliceRecord{number, record.ReceivedAt, record.Reason})
		if record.RequestID != "" {
			replacements = append(replacements, record.RequestID, fmt.Sprintf("строка %d", number))
		}
	}
	return json.Marshal(struct {
		Question string        `json:"question"`
		Records  []aliceRecord `json:"records"`
	}{strings.NewReplacer(replacements...).Replace(question), rows})
}

func (a *Alice) Explain(ctx context.Context, question string, records []Record) (Answer, error) {
	evidence, err := aliceEvidence(question, records)
	if err != nil {
		return Answer{}, err
	}
	requestBody := map[string]any{
		"model":             "gpt://" + a.folder + "/aliceai-llm",
		"max_output_tokens": 900,
		"instructions":      `Объясни причины отказов учебного магазина по приложенным строкам. Код invalid_signature не позволяет установить, была ли подделка или изменение сообщения. Дай объяснение на русском и 1–3 конкретные безопасные проверки. Верни JSON: {"summary":"…","recommendations":["…"],"references":[1]}. В references укажи 1–5 разных целых чисел из поля reference приложенных строк. При общем вопросе выбери по одной подходящей строке для каждой обсуждаемой причины. При вопросе об определённой строке укажи её номер.`,
		"input":             string(evidence),
		"text":              map[string]any{"format": auditAnswerFormat(len(records))},
	}
	raw, err := json.Marshal(requestBody)
	if err != nil {
		return Answer{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, aliceURL, bytes.NewReader(raw))
	if err != nil {
		return Answer{}, err
	}
	req.Header.Set("Authorization", "Api-Key "+a.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.http.Do(req)
	if err != nil {
		return Answer{}, errors.New("Alice AI LLM недоступна или истёк тайм-аут")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return Answer{}, fmt.Errorf("Alice AI LLM вернула HTTP %d", res.StatusCode)
	}
	var result struct {
		Output []struct {
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 128*1024+1))
	if err != nil || len(body) > 128*1024 || json.Unmarshal(body, &result) != nil {
		return Answer{}, errors.New("некорректный ответ Alice AI LLM")
	}
	for _, item := range result.Output {
		for _, content := range item.Content {
			if content.Type != "output_text" {
				continue
			}
			var answer struct {
				Summary         string   `json:"summary"`
				Recommendations []string `json:"recommendations"`
				References      []int    `json:"references"`
			}
			if json.Unmarshal([]byte(content.Text), &answer) != nil {
				continue
			}
			ids, err := resolveReferences(answer.References, records)
			return Answer{answer.Summary, answer.Recommendations, ids}, err
		}
	}
	return Answer{}, errors.New("Alice AI LLM не вернула JSON анализа")
}

func resolveReferences(refs []int, records []Record) ([]string, error) {
	if len(refs) == 0 || len(refs) > len(records) {
		return nil, errInvalidReferences
	}
	ids := make([]string, 0, len(refs))
	seen := make(map[int]bool, len(refs))
	for _, ref := range refs {
		if ref < 1 || ref > len(records) || seen[ref] {
			return nil, errInvalidReferences
		}
		seen[ref] = true
		ids = append(ids, records[ref-1].RequestID)
	}
	return ids, nil
}

func auditAnswerFormat(recordCount int) map[string]any {
	references := make([]int, recordCount)
	for i := range references {
		references[i] = i + 1
	}
	return map[string]any{
		"type":   "json_schema",
		"name":   "audit_analysis",
		"strict": true,
		"schema": map[string]any{
			"type":                 "object",
			"required":             []string{"summary", "recommendations", "references"},
			"additionalProperties": false,
			"properties": map[string]any{
				"summary":         map[string]string{"type": "string"},
				"recommendations": map[string]any{"type": "array", "items": map[string]string{"type": "string"}},
				"references":      map[string]any{"type": "array", "items": map[string]any{"type": "integer", "enum": references}},
			},
		},
	}
}
