package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/identity"
)

const availabilityPath = "/api/v1/usernames/availability"

type checkFunc func(context.Context, string) (bool, error)

func (f checkFunc) UsernameAvailable(ctx context.Context, name string) (bool, error) {
	return f(ctx, name)
}

// 查询专用替身仍然满足 HTTP 层的新接口，意外注册会返回错误。
func (f checkFunc) Register(context.Context, string) (identity.User, error) {
	return identity.User{}, errors.New("unexpected registration in a query test")
}

func healthy(ctx context.Context) error { return ctx.Err() }

func testRouter(t *testing.T, users UserService, check ReadyCheck) http.Handler {
	t.Helper()
	h, err := NewRouter(users, check)
	if err != nil {
		t.Fatalf("NewRouter: %v", err)
	}
	return h
}

// 直接调用 ServeHTTP。请求走真实的路由和中间件，无需启动或占用端口。
func expectJSON(t *testing.T, h http.Handler, req *http.Request, code int, want map[string]any) http.Header {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	res := w.Result()
	defer res.Body.Close()
	t.Logf("%s %s -> %d %s", req.Method, req.URL.RequestURI(), res.StatusCode, w.Body.String())
	if res.StatusCode != code {
		t.Fatalf("status=%d, want %d", res.StatusCode, code)
	}
	typ, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || typ != "application/json" {
		t.Fatalf("Content-Type=%q, want application/json", res.Header.Get("Content-Type"))
	}
	if got := res.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control=%q, want no-store", got)
	}
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("JSON=%#v, want %#v", got, want)
	}
	return res.Header
}

func expectGET(t *testing.T, h http.Handler, path string, code int, want map[string]any) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	expectJSON(t, h, req, code, want)
}

func TestRouterMissingDependencies(t *testing.T) {
	if _, err := NewRouter(nil, healthy); err == nil {
		t.Fatal("expected an error for a missing user service")
	}
	if _, err := NewRouter(identity.NewService(identity.NewStore()), nil); err == nil {
		t.Fatal("expected an error for a missing readiness check")
	}
}

func TestLivezDoesNotQueryDependencies(t *testing.T) {
	var calls int
	h := testRouter(t, checkFunc(func(context.Context, string) (bool, error) {
		calls++
		return false, errors.New("users offline")
	}), func(context.Context) error {
		calls++
		return errors.New("dependency offline")
	})
	expectGET(t, h, "/livez", 200, map[string]any{"status": "alive"})
	if calls != 0 {
		t.Fatalf("liveness checked dependencies %d times", calls)
	}
}

func TestReadyzTransitions(t *testing.T) {
	var failure error
	h := testRouter(t, identity.NewService(identity.NewStore()), func(context.Context) error {
		return failure
	})
	expectGET(t, h, "/readyz", 200, map[string]any{"status": "ready"})
	failure = errors.New("internal dependency details must stay private")
	expectGET(t, h, "/readyz", 503, map[string]any{"status": "not_ready"})
	expectGET(t, h, "/livez", 200, map[string]any{"status": "alive"})
	failure = nil
	expectGET(t, h, "/readyz", 200, map[string]any{"status": "ready"})
}

// 只在 synctest 的虚拟时钟内调用。兜底定时器用于识别遗漏的超时。
func waitForDeadline(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(5 * time.Second):
		return errors.New("no deadline received")
	}
}

func TestReadyzDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := testRouter(t, identity.NewService(identity.NewStore()), waitForDeadline)
		start := time.Now()
		expectGET(t, h, "/readyz", 503, map[string]any{"status": "not_ready"})
		if elapsed := time.Since(start); elapsed != 200*time.Millisecond {
			t.Fatalf("virtual elapsed=%v, want 200ms", elapsed)
		}
	})
}

func TestReadyzEarlierParentDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := testRouter(t, identity.NewService(identity.NewStore()), waitForDeadline)
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
		defer cancel()
		start := time.Now()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/readyz", nil)
		expectJSON(t, h, req, 503, map[string]any{"status": "not_ready"})
		if elapsed := time.Since(start); elapsed != 25*time.Millisecond {
			t.Fatalf("virtual elapsed=%v, want parent deadline at 25ms", elapsed)
		}
	})
}

func TestUsernameLifecycle(t *testing.T) {
	store := identity.NewStore()
	users := identity.NewService(store)
	h := testRouter(t, users, healthy)
	path := availabilityPath + "?username=alice"
	expectGET(t, h, path, 200, map[string]any{"available": true})
	user, err := users.Register(t.Context(), "alice")
	if err != nil {
		t.Fatal(err)
	}
	expectGET(t, h, path, 200, map[string]any{"available": false})
	expectGET(t, h, availabilityPath+"?username=%20alice%20", 200, map[string]any{"available": false})
	expectGET(t, h, availabilityPath+"?username=bob", 200, map[string]any{"available": true})
	if err := store.Delete(user.ID); err != nil {
		t.Fatal(err)
	}
	expectGET(t, h, path, 200, map[string]any{"available": true})
}

func TestUsernameBadInput(t *testing.T) {
	h := testRouter(t, identity.NewService(identity.NewStore()), healthy)
	for _, query := range []string{"", "?username=", "?username=%20%09", "?username=a&username=b"} {
		expectGET(t, h, availabilityPath+query, 400, map[string]any{"error": "invalid_username"})
	}
}

func TestUsernameErrorMapping(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
		key  string
	}{
		{identity.ErrInvalidUsername, 400, "invalid_username"},
		{context.Canceled, 503, "service_unavailable"},
		{context.DeadlineExceeded, 503, "service_unavailable"},
		{errors.New("internal database address"), 500, "internal_error"},
	} {
		h := testRouter(t, checkFunc(func(context.Context, string) (bool, error) {
			// 即使下游错误地带回了 true，HTTP 层也必须先处理错误。
			return true, fmt.Errorf("lookup: %w", tc.err)
		}), healthy)
		expectGET(t, h, availabilityPath+"?username=alice", tc.code, map[string]any{"error": tc.key})
	}
}

func TestUsernameRequestContext(t *testing.T) {
	type markerKey struct{}
	seen := false
	h := testRouter(t, checkFunc(func(ctx context.Context, name string) (bool, error) {
		seen = ctx.Value(markerKey{}) == "req-9" && name == "alice"
		return true, nil
	}), healthy)
	ctx := context.WithValue(t.Context(), markerKey{}, "req-9")
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, availabilityPath+"?username=alice", nil)
	expectJSON(t, h, req, 200, map[string]any{"available": true})
	if !seen {
		t.Fatal("request context or username was lost")
	}
}

func TestUsernameCanceledRequest(t *testing.T) {
	h := testRouter(t, identity.NewService(identity.NewStore()), healthy)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodGet, availabilityPath+"?username=alice", nil)
	expectJSON(t, h, req, 503, map[string]any{"error": "service_unavailable"})
}

func TestUsernameDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := testRouter(t, checkFunc(func(ctx context.Context, _ string) (bool, error) {
			return false, waitForDeadline(ctx)
		}), healthy)
		start := time.Now()
		expectGET(t, h, availabilityPath+"?username=alice", 503, map[string]any{"error": "service_unavailable"})
		if elapsed := time.Since(start); elapsed != time.Second {
			t.Fatalf("virtual elapsed=%v, want 1s", elapsed)
		}
	})
}

func TestRoutingErrors(t *testing.T) {
	h := testRouter(t, identity.NewService(identity.NewStore()), healthy)
	for _, path := range []string{"/", "/unknown", "/livez/"} {
		expectGET(t, h, path, 404, map[string]any{"error": "not_found"})
	}
	for _, path := range []string{"/livez", "/readyz", availabilityPath} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, nil)
		header := expectJSON(t, h, req, 405, map[string]any{"error": "method_not_allowed"})
		if allow := header.Get("Allow"); allow != "GET" {
			t.Fatalf("Allow=%q, want GET", allow)
		}
	}
}
