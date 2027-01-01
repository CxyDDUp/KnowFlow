package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/identity"
)

const registerPath = "/api/v1/users"
const aliceJSON = `{"username":"alice"}`

func registerReq(ctx context.Context, body string) *http.Request {
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, registerPath, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

func registerClock() time.Time {
	return time.Date(2027, 1, 1, 9, 30, 0, 0, time.FixedZone("UTC+8", 8*3600))
}

func wantRegistered(id, name string) map[string]any {
	return map[string]any{"id": id, "username": name, "created_at": "2027-01-01T01:30:00Z"}
}

// 注册专用替身。每个测试只在自己的 goroutine 中访问计数器。
type registrationSpy struct {
	lookups int
	writes  int
	create  func(context.Context, string) (identity.User, error)
}

func (s *registrationSpy) UsernameAvailable(context.Context, string) (bool, error) {
	s.lookups++
	return true, nil
}

func (s *registrationSpy) Register(ctx context.Context, name string) (identity.User, error) {
	s.writes++
	if s.create == nil {
		return identity.User{}, errors.New("unexpected service call")
	}
	return s.create(ctx, name)
}

func TestRegisterLifecycle(t *testing.T) {
	store := identity.NewStoreWithDeps(identity.StoreDeps{
		NextID: func(uint64) (uint64, error) { return 9007199254740993, nil },
		Now:    registerClock,
	})
	h := testRouter(t, identity.NewService(store), healthy)
	path := availabilityPath + "?username=alice"
	expectGET(t, h, path, 200, map[string]any{"available": true})

	req := registerReq(t.Context(), `{"username":"  alice  "}`)
	req.Header.Set("Content-Type", "application/json; charset=UTF-8")
	expectJSON(t, h, req, 201, wantRegistered("9007199254740993", "alice"))
	expectGET(t, h, path, 200, map[string]any{"available": false})
	expectJSON(t, h, registerReq(t.Context(), aliceJSON), 409, map[string]any{"error": "username_taken"})
	users := store.List()
	if len(users) != 1 || users[0].ID != 9007199254740993 || users[0].Username != "alice" {
		t.Fatalf("unexpected users: %+v", users)
	}
}

func TestRegisterMediaType(t *testing.T) {
	spy := &registrationSpy{}
	h := testRouter(t, spy, healthy)
	for _, contentType := range []string{"", "text/plain", "application/jsonx", "application/json; charset=gbk", "application/json; charset"} {
		r := registerReq(t.Context(), aliceJSON)
		r.Header.Del("Content-Type")
		if contentType != "" {
			r.Header.Set("Content-Type", contentType)
		}
		expectJSON(t, h, r, 415, map[string]any{"error": "unsupported_media_type"})
	}
	r := registerReq(t.Context(), aliceJSON)
	r.Header.Add("Content-Type", "text/plain")
	expectJSON(t, h, r, 415, map[string]any{"error": "unsupported_media_type"})
	if spy.writes != 0 || spy.lookups != 0 {
		t.Fatalf("bad media type reached service: %+v", spy)
	}
}

func TestRegisterStrictJSON(t *testing.T) {
	spy := &registrationSpy{}
	h := testRouter(t, spy, healthy)
	for _, body := range []string{
		"", `{`, `[]`, `"alice"`, `{"username":12}`, `{"username":false}`,
		`{"Username":"alice"}`,
		`{"username":"alice","id":"42"}`,
		`{"username":"alice","role":"admin"}`,
		`{"username":"alice","username":"bob"}`,
		`{"username":"alice","\u0075sername":"bob"}`,
		`{"username":"alice"} {"username":"bob"}`,
		`{"username":"alice"} trailing`,
		`{"username":"a` + string([]byte{0xff}) + `"}`,
	} {
		expectJSON(t, h, registerReq(t.Context(), body), 400, map[string]any{"error": "invalid_json"})
	}
	if spy.writes != 0 || spy.lookups != 0 {
		t.Fatalf("bad JSON reached service: %+v", spy)
	}
}

func TestRegisterInvalidUsername(t *testing.T) {
	store := identity.NewStore()
	h := testRouter(t, identity.NewService(store), healthy)
	for _, body := range []string{`{}`, `null`, `{"username":null}`, `{"username":""}`, `{"username":" \t\n "}`} {
		expectJSON(t, h, registerReq(t.Context(), body), 400, map[string]any{"error": "invalid_username"})
	}
	if users := store.List(); len(users) != 0 {
		t.Fatalf("invalid username created a user: %+v", users)
	}
}

func TestRegisterBodyLimit(t *testing.T) {
	const limit = 4096
	store := identity.NewStoreWithDeps(identity.StoreDeps{Now: registerClock})
	h := testRouter(t, identity.NewService(store), healthy)
	// 有效对象后附加空白。必须读取整个正文，不能只解码第一个值。
	exact := aliceJSON + strings.Repeat(" ", limit-len(aliceJSON))
	for _, length := range []int64{limit + 1, -1} {
		r := registerReq(t.Context(), exact+" ")
		r.ContentLength = length
		expectJSON(t, h, r, 413, map[string]any{"error": "body_too_large"})
	}
	expectJSON(t, h, registerReq(t.Context(), exact), 201, wantRegistered("1", "alice"))
	if users := store.List(); len(users) != 1 {
		t.Fatalf("unexpected users: %+v", users)
	}
}

func TestRegisterOnceAndPropagateContext(t *testing.T) {
	type key struct{}
	ctx := context.WithValue(t.Context(), key{}, "request-10")
	spy := &registrationSpy{create: func(ctx context.Context, name string) (identity.User, error) {
		if ctx.Value(key{}) != "request-10" || name != "小明" {
			return identity.User{}, errors.New("lost request context or username")
		}
		return identity.User{ID: 7, Username: name, CreatedAt: registerClock()}, nil
	}}
	h := testRouter(t, spy, healthy)
	expectJSON(t, h, registerReq(ctx, `{"username":"小明"}`), 201, wantRegistered("7", "小明"))
	if spy.writes != 1 || spy.lookups != 0 {
		t.Fatalf("want one register and zero prechecks: %+v", spy)
	}
}

func TestRegisterWrappedErrors(t *testing.T) {
	for _, tc := range []struct {
		err  error
		code int
		key  string
	}{
		{identity.ErrInvalidUsername, 400, "invalid_username"},
		{identity.ErrUsernameTaken, 409, "username_taken"},
		{context.Canceled, 503, "service_unavailable"},
		{context.DeadlineExceeded, 503, "service_unavailable"},
		{errors.New("database details stay internal"), 500, "internal_error"},
	} {
		spy := &registrationSpy{create: func(context.Context, string) (identity.User, error) {
			return identity.User{}, fmt.Errorf("storage: %w", tc.err)
		}}
		h := testRouter(t, spy, healthy)
		expectJSON(t, h, registerReq(t.Context(), aliceJSON), tc.code, map[string]any{"error": tc.key})
		if spy.writes != 1 || spy.lookups != 0 {
			t.Fatalf("unexpected retry or precheck: %+v", spy)
		}
	}
}

func TestRegisterRetryAfterIDFailure(t *testing.T) {
	fail := true
	store := identity.NewStoreWithDeps(identity.StoreDeps{
		Now: registerClock,
		NextID: func(last uint64) (uint64, error) {
			if fail {
				return 0, errors.New("ID provider offline")
			}
			return last + 1, nil
		},
	})
	h := testRouter(t, identity.NewService(store), healthy)
	expectJSON(t, h, registerReq(t.Context(), aliceJSON), 500, map[string]any{"error": "internal_error"})
	expectGET(t, h, availabilityPath+"?username=alice", 200, map[string]any{"available": true})
	fail = false
	expectJSON(t, h, registerReq(t.Context(), aliceJSON), 201, wantRegistered("1", "alice"))
}

func TestRegisterPreCanceled(t *testing.T) {
	spy := &registrationSpy{}
	h := testRouter(t, spy, healthy)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	expectJSON(t, h, registerReq(ctx, aliceJSON), 503, map[string]any{"error": "service_unavailable"})
	if spy.writes != 0 || spy.lookups != 0 {
		t.Fatalf("pre-canceled request reached service: %+v", spy)
	}
}

func TestRegisterDeadline(t *testing.T) {
	for _, budget := range []time.Duration{time.Second, 25 * time.Millisecond} {
		synctest.Test(t, func(t *testing.T) {
			spy := &registrationSpy{create: func(ctx context.Context, _ string) (identity.User, error) {
				return identity.User{}, waitForDeadline(ctx)
			}}
			h := testRouter(t, spy, healthy)
			ctx := t.Context()
			if budget < time.Second {
				parent, cancel := context.WithTimeout(ctx, budget)
				defer cancel()
				ctx = parent
			}
			start := time.Now()
			expectJSON(t, h, registerReq(ctx, aliceJSON), 503, map[string]any{"error": "service_unavailable"})
			if elapsed := time.Since(start); elapsed != budget || spy.writes != 1 {
				t.Fatalf("virtual time=%v, want %v, register calls=%d", elapsed, budget, spy.writes)
			}
		})
	}
}

func TestRegisterCommittedBeforeCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store := identity.NewStoreWithDeps(identity.StoreDeps{Now: registerClock})
	users := identity.NewService(store)
	spy := &registrationSpy{create: func(ctx context.Context, name string) (identity.User, error) {
		u, err := users.Register(ctx, name)
		cancel() // 写入已确认，随后取消，再把成功结果交给 HTTP 层。
		return u, err
	}}
	h := testRouter(t, spy, healthy)
	expectJSON(t, h, registerReq(ctx, aliceJSON), 201, wantRegistered("1", "alice"))
	if !errors.Is(ctx.Err(), context.Canceled) || len(store.List()) != 1 {
		t.Fatal("test must cancel after a confirmed write")
	}
}

func TestRegisterWrongMethod(t *testing.T) {
	h := testRouter(t, identity.NewService(identity.NewStore()), healthy)
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, registerPath, nil)
	header := expectJSON(t, h, r, 405, map[string]any{"error": "method_not_allowed"})
	if allow := header.Get("Allow"); allow != "POST" {
		t.Fatalf("Allow=%q, want POST", allow)
	}
}

func TestRegisterConcurrentSameName(t *testing.T) {
	const total = 100
	ctx := t.Context()
	store := identity.NewStoreWithDeps(identity.StoreDeps{Now: registerClock})
	h := testRouter(t, identity.NewService(store), healthy)
	results := make([]*httptest.ResponseRecorder, total)
	start := make(chan struct{})
	var ready, done sync.WaitGroup
	ready.Add(total)
	for i := range total {
		done.Go(func() {
			body := aliceJSON
			if i%2 == 0 {
				body = `{"username":" alice "}`
			}
			req := registerReq(ctx, body)
			w := httptest.NewRecorder()
			ready.Done()
			<-start
			h.ServeHTTP(w, req)
			results[i] = w
		})
	}
	ready.Wait()
	close(start)
	done.Wait()

	var success, conflict int
	for i, w := range results {
		var body map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		switch w.Code {
		case 201:
			success++
			if body["id"] != "1" || body["username"] != "alice" {
				t.Fatalf("invalid winner: %+v", body)
			}
		case 409:
			conflict++
			if body["error"] != "username_taken" {
				t.Fatalf("invalid conflict: %+v", body)
			}
		default:
			t.Fatalf("request %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	users := store.List()
	t.Logf("201=%d 409=%d users=%d", success, conflict, len(users))
	if success != 1 || conflict != total-1 || len(users) != 1 || users[0].ID != 1 || users[0].Username != "alice" {
		t.Fatalf("unexpected result: 201=%d 409=%d users=%+v", success, conflict, users)
	}
	expectGET(t, h, availabilityPath+"?username=alice", 200, map[string]any{"available": false})
}
