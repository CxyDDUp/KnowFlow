package database

import (
	"context"
	"errors"
	"net"
	"testing"
	"testing/synctest"
	"time"
)

func TestRetry(t *testing.T) {
	for _, want := range []int{2, 5} {
		synctest.Test(t, func(t *testing.T) {
			n := 0
			err := retry(t.Context(), func(context.Context) error {
				n++
				if n == 2 && want == 2 {
					return nil
				}
				return &net.OpError{Op: "dial", Err: errors.New("unreachable")}
			})
			if n != want || (err == nil) != (want == 2) {
				t.Fatalf("calls=%d err=%v", n, err)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	start := time.Now()
	err := retry(ctx, func(context.Context) error { cancel(); return context.Canceled })
	if !errors.Is(err, context.Canceled) || time.Since(start) > time.Second {
		t.Fatal(err)
	}
}
