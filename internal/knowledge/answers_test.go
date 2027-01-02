package knowledge

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
)

func TestCitations(t *testing.T) {
	if _, _, err := parseResponse(`{"answer":"unsupported","sources":[3]}`, []Chunk{{Number: 1}}); err != NoProvider {
		t.Fatal(err)
	}
	if s, refs, err := parseResponse(`{"answer":"unsupported","sources":[]}`, nil); err != nil || s != Refusal || len(refs) != 0 {
		t.Fatal(s, refs, err)
	}
}
func TestRetrieval(t *testing.T) {
	article := os.Getenv("KF_TEST_ARTICLE")
	if article == "" {
		t.Skip("requires disposable MySQL and Elasticsearch")
	}
	ctx := t.Context()
	db, err := database.Open(ctx, os.Getenv("KNOWFLOW_MYSQL_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.SQL.Close()
	handler := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Messages) != 2 || !strings.Contains(input.Messages[1].Content, "讨论") {
			t.Error("evidence missing")
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": `{"answer":"讨论","sources":[1]}`}, "finish_reason": "stop"}}, "usage": Usage{35, 5}})
	}))
	defer handler.Close()
	svc := Open(db.SQL)
	svc.Model = Model{key: "offline", Name: "fixture", limit: 5000, endpoint: handler.URL, DB: db.SQL}
	input := Question{1, "test-answer", "原文写了什么？"}
	ans, err := svc.Ask(ctx, "1", article, "900001", input)
	if err != nil || ans.Text != "讨论" || len(ans.Citations) != 1 || ans.Citations[0].Text != "讨论" {
		t.Fatal(err, ans)
	}
	again, err := svc.Ask(ctx, "1", article, "900002", input)
	if err != nil || again.ID != ans.ID {
		t.Fatal(again, err)
	}
	if _, err = svc.History(ctx, "2", ans.ID); err == nil {
		t.Fatal("other user read answer")
	}
	input.Version = 2
	if _, err = svc.Ask(ctx, "1", article, "900003", input); err != Changed {
		t.Fatal(err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = svc.Evidence(cancelled, article, 1, "讨论"); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
