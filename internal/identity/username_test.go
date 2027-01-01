package identity

import (
	"errors"
	"strings"
	"testing"
)

func TestUsernameBounds(t *testing.T) {
	svc := NewService(NewStore())
	for _, s := range []string{"", "   ", strings.Repeat("你", 65), string([]byte{0xff})} {
		if _, err := svc.Register(t.Context(), s); !errors.Is(err, ErrInvalidUsername) {
			t.Fatal(err)
		}
		if ok, err := svc.UsernameAvailable(t.Context(), s); ok || !errors.Is(err, ErrInvalidUsername) {
			t.Fatal(ok, err)
		}
	}
	for _, s := range []string{"人", "Alice", "alice", strings.Repeat("🦊", 64), "é", "e\u0301"} {
		u, err := svc.Register(t.Context(), " "+s+" ")
		if err != nil || u.Username != s {
			t.Fatal(u, err)
		}
	}
}
