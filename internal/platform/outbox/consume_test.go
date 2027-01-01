package outbox

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestBoundedRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		calls := 0
		err := Retry(t.Context(), func() error { calls++; return errors.New("unavailable") })
		if err == nil || calls != 5 || time.Since(start) != 1500*time.Millisecond {
			t.Fatal(err, calls)
		}
		ctx, cancel := context.WithCancel(t.Context())
		err = Retry(ctx, func() error { cancel(); return errors.New("cancel") })
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}
