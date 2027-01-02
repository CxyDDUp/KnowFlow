package knowledge

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestOffsets(t *testing.T) {
	text := "# 第一节\n公开内容\n\n```go\n# not a heading\n```\n" + strings.Repeat("中文", 1000)
	chunks := Split("123", 4, text)
	if len(chunks) < 4 {
		t.Fatal(len(chunks))
	}
	for _, c := range chunks {
		if !utf8.ValidString(c.Text) || text[c.Start:c.End] != c.Text || len(c.Vector) != 384 || c.Heading != "第一节" {
			t.Fatal(c.Number)
		}
	}
}

func TestModelContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || body["max_tokens"] != float64(512) || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("invalid request")
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"测试摘要"},"finish_reason":"stop"}],"usage":{"prompt_tokens":15,"completion_tokens":4}}`))
	}))
	defer srv.Close()
	m := Model{endpoint: srv.URL, Name: "offline", key: "fixture"}
	got, u, err := m.generate(t.Context(), summarize, "测试文章", 512)
	if err != nil || got != "测试摘要" || u.Input != 15 || u.Output != 4 {
		t.Fatal(got, u, err)
	}
	if _, _, err = m.Complete(t.Context(), summarize, "测试文章", 512); err != NoProvider {
		t.Fatal(err)
	}
}
