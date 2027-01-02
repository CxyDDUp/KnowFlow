//go:build ossintegration

package media

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"
)

// This test is intentionally excluded from ordinary builds and CI. It only
// creates and removes two fresh synthetic objects in a dedicated private bucket.
func TestPrivateOSS(t *testing.T) {
	if os.Getenv("KF_OSS_TEST_BUCKET") == "" || os.Getenv("KF_OSS_TEST_BUCKET") != os.Getenv("KNOWFLOW_OBJECT_BUCKET") || os.Getenv("KNOWFLOW_OBJECT_STORE") != "oss" {
		t.Fatal("explicit dedicated test bucket required")
	}
	store, err := Open()
	if err != nil {
		t.Fatal("invalid OSS configuration")
	}
	var body bytes.Buffer
	if err := png.Encode(&body, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	var nonce [16]byte
	rand.Read(nonce[:])
	key := "knowflow-check-" + hex.EncodeToString(nonce[:])
	stage, verified := "stage/"+key, "verified/"+key
	cleanup := func(name string) {
		c, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if store.Delete(c, name) != nil {
			t.Errorf("remove synthetic object %s manually", name)
		}
	}
	const mime = "image/png"
	signed, err := store.Sign(ctx, stage, mime)
	if err != nil {
		t.Fatal("cannot sign PUT")
	}
	client := &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, signed, bytes.NewReader(body.Bytes()))
	if err != nil {
		t.Fatal("invalid PUT")
	}
	req.Header.Set("Content-Type", mime)
	defer cleanup(stage)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal("signed upload failed")
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("upload status %d", res.StatusCode)
	}
	u, _ := url.Parse(signed)
	u.RawQuery = ""
	res, err = client.Get(u.String())
	if err != nil {
		t.Fatal("anonymous GET failed")
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("unexpected anonymous GET status %d", res.StatusCode)
	}
	check := func(name string) {
		r, err := store.Read(ctx, name)
		if err != nil {
			t.Fatal("authenticated read failed")
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, int64(body.Len()+1)))
		if err != nil || !bytes.Equal(b, body.Bytes()) {
			t.Fatal("stored content mismatch")
		}
	}
	check(stage)
	defer cleanup(verified)
	if store.Write(ctx, verified, Spec{MIME: mime, Size: int64(body.Len())}, bytes.NewReader(body.Bytes())) != nil {
		t.Fatal("write failed")
	}
	check(verified)
}
