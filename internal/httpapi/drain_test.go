package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/CxyDDUp/KnowFlow/internal/identity"
)

func TestDrainProbesAndAdmission(t *testing.T) {
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	store := identity.NewStore()
	checks := 0
	router, err := NewRouterWithLogger(identity.NewService(store), func(ctx context.Context) error {
		checks++
		return ctx.Err()
	}, logger)
	if err != nil {
		t.Fatal(err)
	}
	expectGET(t, router, "/readyz", 200, map[string]any{"status": "ready"})
	router.BeginDrain()
	router.BeginDrain() // Repeated signals must never make an instance ready again.

	ctx := t.Context()
	get := func(path string) *http.Request {
		return httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
	}
	for _, tc := range []struct {
		req  *http.Request
		code int
		want map[string]any
	}{
		{get("/livez"), 200, map[string]any{"status": "alive"}},
		{get("/readyz"), 503, map[string]any{"status": "not_ready"}},
		{registerReq(ctx, aliceJSON), 503, map[string]any{"error": "service_unavailable"}},
		{registerReq(ctx, "{"), 503, map[string]any{"error": "service_unavailable"}},
		{get(availabilityPath + "?username=alice"), 503, map[string]any{"error": "service_unavailable"}},
		{get("/missing"), 404, map[string]any{"error": "not_found"}},
		{get(registerPath), 405, map[string]any{"error": "method_not_allowed"}},
	} {
		out.Reset()
		hdr := expectJSON(t, router, tc.req, tc.code, tc.want)
		e := events(t, &out, 1)[0]
		if e.ID != responseID(t, hdr) || e.Status == nil || *e.Status != tc.code || e.Msg != "http.access" {
			t.Fatalf("drain lost request ID or final status: %+v", e)
		}
	}
	if checks != 1 || len(store.List()) != 0 {
		t.Fatalf("ready checks = %d, created users = %d", checks, len(store.List()))
	}
}

func TestDrainConcurrentTransition(t *testing.T) {
	router, err := NewRouterWithLogger(identity.NewService(identity.NewStore()), healthy, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	const n = 64
	codes := make([]int, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			w := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(ctx, "GET", "/readyz", nil)
			<-start
			router.ServeHTTP(w, req)
			codes[i] = w.Code
		})
	}
	close(start)
	router.BeginDrain()
	wg.Wait()
	for _, code := range codes {
		if code != 200 && code != 503 {
			t.Fatalf("unexpected transition status %d", code)
		}
	}
	expectGET(t, router, "/readyz", 503, map[string]any{"status": "not_ready"})
}
