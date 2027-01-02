package knowledge

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

var (
	NoProvider = errors.New("model unavailable")
	Quota      = errors.New("daily budget exhausted")
)

type Model struct {
	key      string
	Name     string
	limit    int64
	endpoint string
	DB       *sql.DB
}

func Configured(db *sql.DB) Model {
	name := os.Getenv("KNOWFLOW_DEEPSEEK_MODEL")
	if name == "" {
		name = "deepseek-flash"
	}
	limit, _ := strconv.ParseInt(os.Getenv("KNOWFLOW_AI_DAILY_TOKENS"), 10, 64)
	return Model{os.Getenv("DEEPSEEK_API_KEY"), name, limit, "https://api.deepseek.com/chat/completions", db}
}
func (m Model) enabled() bool { return m.key != "" && m.limit > 0 }

type Usage struct {
	Input  int64 `json:"prompt_tokens"`
	Output int64 `json:"completion_tokens"`
}

// Reserve a conservative upper bound before every attempt, including retries.
// An ambiguous response keeps its reservation so outages cannot exhaust credit.
func (m Model) reserve(ctx context.Context, n int64, day string) error {
	if !m.enabled() {
		return NoProvider
	}
	if _, err := m.DB.ExecContext(ctx, "INSERT IGNORE INTO model_usage(day_utc,reserved_tokens) VALUES(?,0)", day); err != nil {
		return err
	}
	r, err := m.DB.ExecContext(ctx, "UPDATE model_usage SET reserved_tokens=reserved_tokens+? WHERE day_utc=? AND reserved_tokens+?<=?", n, day, n, m.limit)
	if err != nil {
		return err
	}
	if affected, _ := r.RowsAffected(); affected != 1 {
		return Quota
	}
	return nil
}

func (m Model) Complete(ctx context.Context, system, input string, maxTokens int) (string, Usage, error) {
	if !m.enabled() {
		return "", Usage{}, NoProvider
	}
	day := time.Now().UTC().Format("2006-01-02")
	n := int64(len(system) + len(input) + maxTokens + 128)
	if err := m.reserve(ctx, n, day); err != nil {
		return "", Usage{}, err
	}
	text, usage, err := m.generate(ctx, system, input, maxTokens)
	if err != nil {
		return "", usage, err
	}
	if usage.Input > 0 && usage.Output > 0 {
		_, err = m.DB.ExecContext(ctx, `UPDATE model_usage SET reserved_tokens=reserved_tokens-?+?,input_tokens=input_tokens+?,output_tokens=output_tokens+? WHERE day_utc=?`, n, usage.Input+usage.Output, usage.Input, usage.Output, day)
	}
	return text, usage, err
}
func (m Model) generate(ctx context.Context, system, input string, maxTokens int) (string, Usage, error) {
	body, err := json.Marshal(map[string]any{"model": m.Name, "max_tokens": maxTokens, "temperature": 0, "thinking": map[string]string{"type": "disabled"}, "stream": false,
		"messages": []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": input}}})
	if err != nil {
		return "", Usage{}, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", m.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", Usage{}, NoProvider
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+m.key)
	client := http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return "", Usage{}, NoProvider
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", Usage{}, NoProvider
	}
	var response struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Reason string `json:"finish_reason"`
		} `json:"choices"`
		Usage Usage `json:"usage"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&response) != nil || len(response.Choices) == 0 || response.Choices[0].Reason != "stop" || strings.TrimSpace(response.Choices[0].Message.Content) == "" {
		return "", Usage{}, NoProvider
	}
	return strings.TrimSpace(response.Choices[0].Message.Content), response.Usage, nil
}
