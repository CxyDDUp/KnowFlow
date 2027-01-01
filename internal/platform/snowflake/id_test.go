package snowflake

import (
	"context"
	"testing"
)

func TestCollisionBurstAndRollback(t *testing.T) {
	now, last := int64(100), int64(0)
	reserve := func(ctx context.Context, ms int64) (int64, error) { last = max(last+1, ms); return last, nil }
	a, b := &Generator{reserve: reserve, now: func() int64 { return now }}, &Generator{reserve: reserve, now: func() int64 { return now }}
	seen := map[string]bool{}
	for i := range 9000 {
		if i == 4000 {
			now = 50
		}
		for _, g := range []*Generator{a, b} {
			id, err := g.Next(t.Context())
			if err != nil || seen[id] {
				t.Fatal(id, err)
			}
			seen[id] = true
		}
	}
}
