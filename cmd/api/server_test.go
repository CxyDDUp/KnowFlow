package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/httpapi"
	"github.com/CxyDDUp/KnowFlow/internal/identity"
	"github.com/CxyDDUp/KnowFlow/internal/platform/config"
)

func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.Load(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	// 仅测试向系统申请临时端口。正式配置要求端口非零。
	cfg.Store = "memory"
	cfg.Addr = "127.0.0.1:0"
	return cfg
}

func newTestRouter(t *testing.T, users httpapi.UserService) *httpapi.Router {
	t.Helper()
	h, err := httpapi.NewRouterWithLogger(users, func(ctx context.Context) error {
		return ctx.Err()
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestServerTimeoutMapping(t *testing.T) {
	cfg := config.Config{
		Addr:              "127.0.0.1:9091",
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       7 * time.Second,
		WriteTimeout:      8 * time.Second,
		IdleTimeout:       42 * time.Second,
	}
	router := newTestRouter(t, identity.NewService(identity.NewStore()))
	srv := newServer(cfg, router)
	if srv.Addr != cfg.Addr || srv.Handler != router || srv.ReadHeaderTimeout != cfg.ReadHeaderTimeout ||
		srv.ReadTimeout != cfg.ReadTimeout || srv.WriteTimeout != cfg.WriteTimeout || srv.IdleTimeout != cfg.IdleTimeout {
		t.Fatal("http.Server did not receive all configured values")
	}
}

func TestServerBusyPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg := testConfig(t)
	cfg.Addr = ln.Addr().String()
	var out bytes.Buffer
	err = run(cfg, "", slog.New(slog.NewJSONHandler(&out, nil)))
	if !errors.Is(err, syscall.EADDRINUSE) || strings.Contains(out.String(), "http.listening") {
		t.Fatalf("busy port reported a successful start: %v %s", err, out.String())
	}
}

func TestServerEarlyServeError(t *testing.T) {
	cfg := testConfig(t)
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		t.Fatal(err)
	}
	ln.Close()
	router := newTestRouter(t, identity.NewService(identity.NewStore()))
	err = serve(t.Context(), ln, router, cfg, slog.New(slog.DiscardHandler))
	if !errors.Is(err, net.ErrClosed) {
		t.Fatalf("expected closed listener error before any signal, got %v", err)
	}
}

// 虚拟监听器不创建系统连接，使 synctest 能准确推进停机倒计时。
type quietListener struct {
	closed chan struct{}
	once   sync.Once
}

func (l *quietListener) Accept() (net.Conn, error) {
	<-l.closed
	return nil, net.ErrClosed
}

func (l *quietListener) Addr() net.Addr { return &net.TCPAddr{Port: 8080} }

func (l *quietListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func TestServerDrainDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := testConfig(t)
		cfg.DrainDelay = 2 * time.Second
		cfg.ShutdownTimeout = time.Second
		ln := &quietListener{closed: make(chan struct{})}
		router := newTestRouter(t, identity.NewService(identity.NewStore()))
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		result := make(chan error, 1)
		go func() { result <- serve(ctx, ln, router, cfg, slog.New(slog.DiscardHandler)) }()
		synctest.Wait()
		start := time.Now()
		stop()
		synctest.Wait()

		select {
		case <-ln.closed:
			t.Fatal("closed listener before the readiness window elapsed")
		default:
		}
		for path, want := range map[string]int{"/readyz": 503, "/livez": 200} {
			w := httptest.NewRecorder()
			router.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), "GET", path, nil))
			if w.Code != want {
				t.Fatalf("%s got %d, want %d", path, w.Code, want)
			}
		}
		<-ln.closed
		if elapsed := time.Since(start); elapsed != cfg.DrainDelay {
			t.Fatalf("listener closed after %s, want %s", elapsed, cfg.DrainDelay)
		}
		if err := <-result; err != nil {
			t.Fatalf("unexpected shutdown error: %v", err)
		}
	})
}

// 用真实 TCP 连接验证 Shutdown 与 Close。只暂停第一条测试请求，不给生产代码加延时。
type heldService struct {
	httpapi.UserService
	entered chan struct{}
	release chan struct{}
}

func (s *heldService) Register(ctx context.Context, name string) (identity.User, error) {
	close(s.entered)
	select {
	case <-s.release:
		return s.UserService.Register(ctx, name)
	case <-ctx.Done():
		return identity.User{}, ctx.Err()
	}
}

type observedListener struct {
	net.Listener
	closed chan struct{}
	once   sync.Once
}

func (l *observedListener) Close() error {
	err := l.Listener.Close()
	l.once.Do(func() { close(l.closed) })
	return err
}

type postResult struct {
	status int
	body   string
	id     string
	err    error
}

func postUser(ctx context.Context, addr string) postResult {
	req, err := http.NewRequestWithContext(ctx, "POST", "http://"+addr+"/api/v1/users",
		strings.NewReader(`{"username":"alice"}`))
	if err != nil {
		return postResult{err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return postResult{err: err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return postResult{resp.StatusCode, string(body), resp.Header.Get("X-Request-ID"), err}
}

func within[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case result := <-ch:
		return result
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		var zero T
		return zero
	}
}

func exerciseShutdown(t *testing.T, force bool) {
	t.Helper()
	cfg := testConfig(t)
	if force {
		cfg.ShutdownTimeout = 50 * time.Millisecond
	}
	tcp, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		t.Fatal(err)
	}
	ln := &observedListener{Listener: tcp, closed: make(chan struct{})}
	defer ln.Close()

	store := identity.NewStore()
	users := &heldService{
		UserService: identity.NewService(store),
		entered:     make(chan struct{}),
		release:     make(chan struct{}),
	}
	router := newTestRouter(t, users)
	stopCtx, stop := context.WithCancel(t.Context())
	defer stop()
	var out bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&out, nil))
	done := make(chan error, 1)
	go func() { done <- serve(stopCtx, ln, router, cfg, logger) }()
	response := make(chan postResult, 1)
	clientCtx := t.Context()
	go func() { response <- postUser(clientCtx, ln.Addr().String()) }()

	within(t, users.entered, "Register to begin")
	stop()
	within(t, ln.closed, "listener close")
	if !force {
		select {
		case err := <-done:
			t.Fatalf("serve exited before the admitted request completed: %v", err)
		default:
		}
		close(users.release)
	}

	got := within(t, response, "HTTP result")
	err = within(t, done, "server exit")
	if force {
		if !errors.Is(err, context.DeadlineExceeded) || got.err == nil || len(store.List()) != 0 ||
			!strings.Contains(out.String(), "http.forced_close") || strings.Contains(out.String(), "http.stopped") {
			t.Fatalf("forced shutdown: server=%v client=%+v logs=%s", err, got, out.String())
		}
		t.Log("shutdown deadline reached; connection closed; no user created")
		return
	}
	if err != nil || got.err != nil || got.status != 201 || got.id == "" ||
		!strings.Contains(got.body, `"username":"alice"`) || len(store.List()) != 1 ||
		!strings.Contains(out.String(), "http.stopped") || strings.Contains(out.String(), "http.forced_close") {
		t.Fatalf("graceful shutdown: server=%v client=%+v logs=%s", err, got, out.String())
	}
	t.Logf("registration finished after listener closed: status=%d users=%d request_id=%s", got.status, len(store.List()), got.id)
}

func TestServerFinishesRegistration(t *testing.T) { exerciseShutdown(t, false) }

func TestServerForcesCloseOnTimeout(t *testing.T) { exerciseShutdown(t, true) }
