package knowledge

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
)

// The evaluator passes questions and article IDs only. No reference answers
// or annotations are available to retrieval.
func TestEvaluation(t *testing.T) {
	path := os.Getenv("KF_EVAL_INPUT")
	if path == "" {
		t.Skip("requires isolated evaluation fixtures")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var inputs []struct{ Article, Question string }
	if err = json.Unmarshal(raw, &inputs); err != nil {
		t.Fatal(err)
	}
	db, err := database.Open(t.Context(), os.Getenv("KNOWFLOW_MYSQL_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.SQL.Close()
	service := Open(db.SQL)
	result := make([][]int, len(inputs))
	for i, q := range inputs {
		evidence, err := service.Evidence(t.Context(), q.Article, 1, q.Question)
		if err != nil {
			t.Fatal(i, err)
		}
		result[i] = []int{}
		for _, c := range evidence {
			result[i] = append(result[i], c.Number)
		}
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path+".out", data, 0600); err != nil {
		t.Fatal(err)
	}
}
