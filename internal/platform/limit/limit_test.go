package limit

import (
	"testing"
	"time"
)

func TestFallback(t *testing.T) {
	l := Limiter{}
	now := time.Now()
	for range 30 {
		if l.fallback("ip", now) != 0 {
			t.Fatal("premature limit")
		}
	}
	if l.fallback("ip", now) != 2 || l.fallback("other", now) != 0 || l.fallback("ip", now.Add(2*time.Second)) != 0 {
		t.Fatal("refill or isolation")
	}
}
