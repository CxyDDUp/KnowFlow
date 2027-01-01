package account

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"
)

func TestTokenScopeExpiryAndSignature(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	s := Sessions{key: key}
	token, err := s.sign("42", "7", "access", "example", time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.parse(token, "access")
	if err != nil || c.Subject != "42" || c.Device != "7" {
		t.Fatal(c, err)
	}
	if _, err = s.parse(token, "refresh"); err != ErrAuth {
		t.Fatal("wrong audience")
	}
	if _, err = s.parse(token+"x", "access"); err != ErrAuth {
		t.Fatal("invalid signature")
	}
	expired, err := s.sign("42", "7", "access", "expired", time.Now().Add(-time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.parse(expired, "access"); err != ErrAuth {
		t.Fatal("expired")
	}
}
