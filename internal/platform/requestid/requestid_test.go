package requestid_test

import (
	"context"
	"testing"

	"github.com/CxyDDUp/KnowFlow/internal/platform/requestid"
)

func TestRequestIDContext(t *testing.T) {
	parent, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := requestid.With(parent, "first")
	second := requestid.With(first, "second")
	if requestid.From(parent) != "" || requestid.From(first) != "first" || requestid.From(second) != "second" {
		t.Fatal("request IDs must stay scoped to each derived context")
	}
	cancel()
	if second.Err() != context.Canceled {
		t.Fatal("lost parent cancellation")
	}
}
