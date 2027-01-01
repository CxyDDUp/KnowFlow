package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/identity"
	"github.com/CxyDDUp/KnowFlow/internal/platform/requestid"
	"github.com/gin-gonic/gin"
)

type logEvent struct {
	Msg             string   `json:"msg"`
	Level           string   `json:"level"`
	ID              string   `json:"request_id"`
	Method          string   `json:"method"`
	Path            string   `json:"path"`
	Status          *int     `json:"status"`
	Duration        *float64 `json:"duration_ms"`
	Interrupted     *bool    `json:"interrupted"`
	ResponseWritten *bool    `json:"response_written"`
}

func loggedRouter(t *testing.T, users UserService, check ReadyCheck) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	h, err := NewRouterWithLogger(users, check, logger)
	if err != nil {
		t.Fatal(err)
	}
	return h, &out
}

func events(t *testing.T, out *bytes.Buffer, count int) []logEvent {
	t.Helper()
	if strings.Contains(out.String(), "PRIVATE-") {
		t.Fatal("logs contain private input, error or panic text")
	}
	lines := bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n"))
	if len(lines) != count {
		t.Fatalf("got %d log lines, want %d", len(lines), count)
	}
	result := make([]logEvent, count)
	for i, line := range lines {
		if err := json.Unmarshal(line, &result[i]); err != nil {
			t.Fatalf("log line %d: %v", i, err)
		}
		if result[i].ID == "" {
			t.Fatalf("missing request_id at line %d", i)
		}
	}
	return result
}

func responseID(t *testing.T, header http.Header) string {
	t.Helper()
	ids := header.Values("X-Request-ID")
	if len(ids) != 1 || strings.TrimSpace(ids[0]) == "" || strings.Contains(ids[0], "PRIVATE-") {
		t.Fatal("want one nonempty server-generated response ID")
	}
	return ids[0]
}

func checkAccess(t *testing.T, e logEvent, id, method, path string, code int, level string, interrupted bool) {
	t.Helper()
	if e.Msg != "http.access" || e.ID != id || e.Method != method || e.Path != path || e.Level != level ||
		e.Status == nil || *e.Status != code || e.Duration == nil || *e.Duration < 0 ||
		e.Interrupted == nil || *e.Interrupted != interrupted {
		t.Fatalf("bad access record %+v, want id=%s %s %s %d %s interrupted=%t", e, id, method, path, code, level, interrupted)
	}
}

func checkPanicEvent(t *testing.T, e logEvent, id, path string, written bool) {
	t.Helper()
	if e.Msg != "http.panic" || e.Level != "ERROR" || e.ID != id || e.Path != path ||
		e.ResponseWritten == nil || *e.ResponseWritten != written {
		t.Fatalf("bad panic record: %+v", e)
	}
}

func TestMiddlewareRequiresLogger(t *testing.T) {
	if _, err := NewRouterWithLogger(identity.NewService(identity.NewStore()), healthy, nil); err == nil {
		t.Fatal("NewRouterWithLogger should reject a missing logger")
	}
}

type parentMarker struct{}

// 只包一层真实仓库，观察 Service 交给仓库的 ctx。此替身只用于串行请求。
type observedRepo struct {
	*identity.Store
	createID string
	lookupID string
}

func observedID(ctx context.Context) string {
	if _, ok := ctx.Deadline(); !ok || ctx.Value(parentMarker{}) != "parent" {
		return ""
	}
	return requestid.From(ctx)
}

func (r *observedRepo) Create(ctx context.Context, name string) (identity.User, error) {
	r.createID = observedID(ctx)
	return r.Store.Create(ctx, name)
}

func (r *observedRepo) GetByUsername(ctx context.Context, name string) (identity.User, error) {
	r.lookupID = observedID(ctx)
	return r.Store.GetByUsername(ctx, name)
}

func TestMiddlewareRequestIDThroughService(t *testing.T) {
	repo := &observedRepo{Store: identity.NewStoreWithDeps(identity.StoreDeps{Now: registerClock})}
	h, out := loggedRouter(t, identity.NewService(repo), healthy)
	ctx := context.WithValue(t.Context(), parentMarker{}, "parent")
	req := registerReq(ctx, aliceJSON)
	req.Header.Add("X-Request-ID", "PRIVATE-forged-1")
	req.Header.Add("X-Request-ID", "PRIVATE-forged-2")
	created := expectJSON(t, h, req, 201, wantRegistered("1", "alice"))
	createID := responseID(t, created)
	q := httptest.NewRequestWithContext(ctx, http.MethodGet, availabilityPath+"?username=alice", nil)
	q.Header.Set("X-Request-ID", createID)
	checked := expectJSON(t, h, q, 200, map[string]any{"available": false})
	lookupID := responseID(t, checked)
	if createID == lookupID || repo.createID != createID || repo.lookupID != lookupID {
		t.Fatal("expected a fresh ID per request, preserved through Service and Repository")
	}
	logs := events(t, out, 2)
	checkAccess(t, logs[0], createID, "POST", registerPath, 201, "INFO", false)
	checkAccess(t, logs[1], lookupID, "GET", availabilityPath, 200, "INFO", false)
	t.Logf("POST %s id=%s, GET %s id=%s", registerPath, createID, availabilityPath, lookupID)
}

func TestMiddlewareStatusAndPrivacy(t *testing.T) {
	ctx := t.Context()
	h, out := loggedRouter(t, identity.NewService(identity.NewStore()), func(context.Context) error {
		return errors.New("PRIVATE-dependency")
	})
	req := func(method, path string) *http.Request {
		return httptest.NewRequestWithContext(ctx, method, path, nil)
	}
	wrongType := registerReq(ctx, aliceJSON)
	wrongType.Header.Set("Content-Type", "text/plain")
	const body = `{"username":"PRIVATE-body"}`
	cases := []struct {
		req    *http.Request
		method string
		path   string
		status int
		level  string
	}{
		{req("GET", "/livez"), "GET", "/livez", 200, "INFO"},
		{req("GET", "/readyz"), "GET", "/readyz", 503, "ERROR"},
		{registerReq(ctx, body), "POST", registerPath, 201, "INFO"},
		{registerReq(ctx, body), "POST", registerPath, 409, "WARN"},
		{registerReq(ctx, "{"), "POST", registerPath, 400, "WARN"},
		{registerReq(ctx, strings.Repeat("x", maxRegisterBody+1)), "POST", registerPath, 413, "WARN"},
		{wrongType, "POST", registerPath, 415, "WARN"},
		{req("GET", availabilityPath+"?username=PRIVATE-query"), "GET", availabilityPath, 200, "INFO"},
		{req("GET", "/PRIVATE-path?token=PRIVATE-token"), "GET", "unmatched", 404, "WARN"},
		{req("GET", registerPath), "GET", "unmatched", 405, "WARN"},
		{req("PRIVATE-METHOD", "/livez"), "OTHER", "unmatched", 405, "WARN"},
	}
	for i, tc := range cases {
		out.Reset()
		tc.req.Header.Set("X-Request-ID", "PRIVATE-forged")
		tc.req.Header.Set("Authorization", "Bearer PRIVATE-token")
		tc.req.Header.Set("Cookie", "session=PRIVATE-cookie")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, tc.req)
		res := w.Result()
		res.Body.Close()
		if res.StatusCode != tc.status || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("case %d: status=%d headers=%v", i, res.StatusCode, res.Header)
		}
		id := responseID(t, res.Header)
		checkAccess(t, events(t, out, 1)[0], id, tc.method, tc.path, tc.status, tc.level, false)
	}
}

func TestMiddlewareDuration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		users := identity.NewService(identity.NewStore())
		quick := func(context.Context) error {
			<-time.After(250 * time.Microsecond)
			return nil
		}
		for _, tc := range []struct {
			check ReadyCheck
			code  int
			ms    float64
			level string
		}{
			{quick, 200, 0.25, "INFO"},
			{waitForDeadline, 503, 200, "ERROR"},
		} {
			h, out := loggedRouter(t, users, tc.check)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "GET", "/readyz", nil))
			e := events(t, out, 1)[0]
			checkAccess(t, e, responseID(t, w.Header()), "GET", "/readyz", tc.code, tc.level, false)
			if *e.Duration != tc.ms {
				t.Fatalf("duration_ms=%v, want %v", *e.Duration, tc.ms)
			}
		}
	})
}

func TestMiddlewareServiceError(t *testing.T) {
	h, out := loggedRouter(t, checkFunc(func(context.Context, string) (bool, error) {
		return false, errors.New("PRIVATE-database-error")
	}), healthy)
	r := httptest.NewRequestWithContext(t.Context(), "GET", availabilityPath+"?username=alice", nil)
	hdr := expectJSON(t, h, r, 500, map[string]any{"error": "internal_error"})
	checkAccess(t, events(t, out, 1)[0], responseID(t, hdr), "GET", availabilityPath, 500, "ERROR", false)
}

func TestMiddlewareRecovery(t *testing.T) {
	// Gin 的默认异常输出是另一条通道。此测试不并行运行，结束后还原。
	var ginOutput bytes.Buffer
	original := gin.DefaultErrorWriter
	gin.DefaultErrorWriter = &ginOutput
	t.Cleanup(func() { gin.DefaultErrorWriter = original })

	h, out := loggedRouter(t, checkFunc(func(context.Context, string) (bool, error) {
		panic("PRIVATE-panic")
	}), healthy)
	r := httptest.NewRequestWithContext(t.Context(), "GET", availabilityPath+"?username=PRIVATE-query", nil)
	r.Header.Set("Cookie", "session=PRIVATE-cookie")
	hdr := expectJSON(t, h, r, 500, map[string]any{"error": "internal_error"})
	id := responseID(t, hdr)
	logs := events(t, out, 2)
	checkPanicEvent(t, logs[0], id, availabilityPath, false)
	checkAccess(t, logs[1], id, "GET", availabilityPath, 500, "ERROR", false)
	if strings.Contains(ginOutput.String(), "PRIVATE-") {
		t.Fatal("Gin wrote private input to its default error writer")
	}

	out.Reset()
	live := httptest.NewRequestWithContext(t.Context(), "GET", "/livez", nil)
	liveID := responseID(t, expectJSON(t, h, live, 200, map[string]any{"status": "alive"}))
	if liveID == id {
		t.Fatal("reused panic request ID")
	}
	checkAccess(t, events(t, out, 1)[0], liveID, "GET", "/livez", 200, "INFO", false)
}

// 下面的路由只存在于测试引擎，线上不暴露触发 panic 的入口。
func probeRouter(f gin.HandlerFunc) (http.Handler, *bytes.Buffer) {
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	r := gin.New()
	r.Use(withRequestID, accessLog(logger), recoverPanic(logger))
	r.GET("/probe/:id", f)
	return r, &out
}

func TestMiddlewareRouteTemplate(t *testing.T) {
	h, out := probeRouter(func(c *gin.Context) { c.Status(http.StatusNoContent) })
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "GET", "/probe/PRIVATE-param", nil))
	checkAccess(t, events(t, out, 1)[0], responseID(t, w.Header()), "GET", "/probe/:id", 204, "INFO", false)
}

// 直接调 ServeHTTP 时没有外层的 net/http.Server，测试替它捕获终止信号。
func catchAbort(h http.Handler, w http.ResponseWriter, r *http.Request) (value any) {
	defer func() { value = recover() }()
	h.ServeHTTP(w, r)
	return nil
}

func TestMiddlewarePanicAfterWrite(t *testing.T) {
	h, out := probeRouter(func(c *gin.Context) {
		c.String(http.StatusAccepted, "partial")
		panic("PRIVATE-late")
	})
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), "GET", "/probe/PRIVATE-param", nil)
	if catchAbort(h, w, r) != http.ErrAbortHandler {
		t.Fatal("partial response must be interrupted via http.ErrAbortHandler")
	}
	if w.Code != 202 || w.Body.String() != "partial" {
		t.Fatal("must not rewrite the status or append an error body")
	}
	id := responseID(t, w.Header())
	logs := events(t, out, 2)
	checkPanicEvent(t, logs[0], id, "/probe/:id", true)
	checkAccess(t, logs[1], id, "GET", "/probe/:id", 202, "ERROR", true)
}

func TestMiddlewareAbortHandler(t *testing.T) {
	h, out := probeRouter(func(c *gin.Context) { panic(http.ErrAbortHandler) })
	w := httptest.NewRecorder()
	r := httptest.NewRequestWithContext(t.Context(), "GET", "/probe/PRIVATE-param", nil)
	if catchAbort(h, w, r) != http.ErrAbortHandler || w.Body.Len() != 0 {
		t.Fatal("explicit transport abort must be propagated without a new response")
	}
	// 此时仅服务端拥有 ID，响应头尚未真正发出。
	checkAccess(t, events(t, out, 1)[0], responseID(t, w.Header()), "GET", "/probe/:id", 0, "ERROR", true)
}

func TestMiddlewareConcurrentRegistrations(t *testing.T) {
	const n = 100
	store := identity.NewStore()
	h, out := loggedRouter(t, identity.NewService(store), healthy)
	ctx := t.Context()
	results := make([]*httptest.ResponseRecorder, n)
	start := make(chan struct{})
	var ready, done sync.WaitGroup
	ready.Add(n)
	for i := range n {
		done.Go(func() {
			req := registerReq(ctx, aliceJSON)
			req.Header.Set("X-Request-ID", "PRIVATE-replayed")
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

	// 日志顺序由调度决定。按响应头里的 ID 逐条匹配 HTTP 状态。
	pending := make(map[string]int, n)
	levels := map[int]string{201: "INFO", 409: "WARN"}
	created := 0
	for _, w := range results {
		id := responseID(t, w.Header())
		if _, exists := pending[id]; exists || levels[w.Code] == "" {
			t.Fatalf("duplicate ID or bad status: %q %d", id, w.Code)
		}
		pending[id] = w.Code
		if w.Code == 201 {
			created++
		}
	}
	for _, e := range events(t, out, n) {
		status, ok := pending[e.ID]
		if !ok {
			t.Fatalf("duplicate or unknown log ID %q", e.ID)
		}
		checkAccess(t, e, e.ID, "POST", registerPath, status, levels[status], false)
		delete(pending, e.ID)
	}
	if len(pending) != 0 || created != 1 || len(store.List()) != 1 {
		t.Fatalf("unmatched=%d created=%d users=%d", len(pending), created, len(store.List()))
	}
	t.Logf("%d unique IDs, %d matched logs, 201=%d, 409=%d", n, n, created, n-created)
}
