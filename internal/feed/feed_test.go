package feed

import (
	"testing"
	"time"
)

func TestScope(t *testing.T) {
	now := time.Now().UTC().Add(-time.Second)
	c := Cursor{"following", "123", now, now, "456", 0}
	for _, tc := range []struct {
		channel, uid string
		valid        bool
	}{{"following", "123", true}, {"hot", "123", false}, {"following", "789", false}} {
		_, err := Parse(c.String(), tc.channel, tc.uid)
		if (err == nil) != tc.valid {
			t.Fatal(tc, err)
		}
	}
	c.AsOf = now.Add(-31 * time.Minute)
	if _, err := Parse(c.String(), "following", "123"); err == nil {
		t.Fatal("expired")
	}
}
