package media

import (
	"net/url"
	"strings"
	"testing"
)

func TestLimits(t *testing.T) {
	for _, tc := range []struct {
		mime string
		size int64
	}{{"image/jpeg", 10 << 20}, {"image/png", 10 << 20}, {"image/webp", 10 << 20}, {"video/mp4", 200 << 20}} {
		s := Spec{tc.mime, tc.size, strings.Repeat("a", 64)}
		if !s.valid() {
			t.Fatal(s)
		}
		s.Size++
		if s.valid() {
			t.Fatal("too large")
		}
	}
}
func TestOSSOfflineSigning(t *testing.T) {
	t.Setenv("KNOWFLOW_OBJECT_STORE", "oss")
	t.Setenv("KNOWFLOW_OBJECT_REGION", "cn-hangzhou")
	t.Setenv("KNOWFLOW_OBJECT_BUCKET", "test-knowflow")
	t.Setenv("KNOWFLOW_OBJECT_ENDPOINT", "https://oss-cn-hangzhou.aliyuncs.com")
	t.Setenv("KNOWFLOW_OBJECT_ACCESS", "offline-example")
	t.Setenv("KNOWFLOW_OBJECT_SECRET", "offline-signing-fixture")
	store, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := store.Sign(t.Context(), "stage/123", "image/png")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Path != "/stage/123" || u.Query().Get("x-oss-expires") != "300" || u.Query().Get("x-oss-signature") == "" {
		t.Fatal("unexpected OSS signature format")
	}
}
