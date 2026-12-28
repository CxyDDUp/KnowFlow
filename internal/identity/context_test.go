package identity

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// 按顺序读。前两项检查入口，接着看执行中、已提交，最后看锁竞争。

func TestContextPreCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	repo := &repoSpy{}
	svc := NewService(repo)
	u, err := svc.Register(ctx, "alice")
	if u != (User{}) || !errors.Is(err, context.Canceled) {
		t.Errorf("Register: got (%+v, %v), want empty user and context.Canceled", u, err)
	}
	free, err := svc.UsernameAvailable(ctx, "alice")
	if free || !errors.Is(err, context.Canceled) {
		t.Errorf("UsernameAvailable: got (%t, %v), want false and context.Canceled", free, err)
	}
	if len(repo.creates)+len(repo.lookups) != 0 {
		t.Fatalf("canceled calls reached repository: %+v", repo)
	}
}

func TestContextStoreCanceled(t *testing.T) {
	store := NewStore()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if _, err := store.Create(ctx, "alice"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Create: got %v, want context.Canceled", err)
	}
	if _, err := store.GetByUsername(ctx, "alice"); !errors.Is(err, context.Canceled) {
		t.Fatalf("GetByUsername: got %v, want context.Canceled", err)
	}
	if len(store.List()) != 0 {
		t.Fatal("canceled create left a user behind")
	}
	// 新请求应能用同一个名字和第一个 ID 注册。
	u := mustCreate(t, store, "alice")
	if u.ID != 1 {
		t.Fatalf("canceled create consumed an ID: next user is %+v", u)
	}
	checkUser(t, store, u)
}

// 每个测试单独创建，只允许调用一次。两个通道分别表示进入仓库、离开仓库。
// 只在 synctest.Test 里使用。一分钟是虚拟时间，用来发现丢失的 ctx。
type waitingRepo struct {
	entered chan struct{}
	exited  chan struct{}
}

func newWaitingRepo() *waitingRepo {
	return &waitingRepo{entered: make(chan struct{}), exited: make(chan struct{})}
}

func (r *waitingRepo) wait(ctx context.Context) (User, error) {
	close(r.entered)
	defer close(r.exited)
	select {
	case <-ctx.Done():
		return User{}, ctx.Err()
	case <-time.After(time.Minute):
		return User{}, errors.New("repository never received cancellation")
	}
}

func (r *waitingRepo) Create(ctx context.Context, name string) (User, error) {
	return r.wait(ctx)
}

func (r *waitingRepo) GetByUsername(ctx context.Context, name string) (User, error) {
	return r.wait(ctx)
}

func TestContextCancelDuringRegister(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		repo := newWaitingRepo()
		svc := NewService(repo)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		result := make(chan error, 1)
		go func() {
			_, err := svc.Register(ctx, "alice")
			result <- err
		}()

		// 先让注册运行到等待点。这里不靠睡眠猜测调度顺序。
		synctest.Wait()
		select {
		case <-repo.entered:
		default:
			t.Fatal("Register did not reach the repository")
		}
		select {
		case <-repo.exited:
			t.Fatal("repository exited before cancellation")
		default:
		}

		cancel()
		if err := <-result; !errors.Is(err, context.Canceled) {
			t.Fatalf("Register: got %v, want context.Canceled", err)
		}
		select {
		case <-repo.exited:
		default:
			t.Fatal("Register returned while the repository was still running")
		}
	})
}

func TestContextDeadlineDuringLookup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const budget = 50 * time.Millisecond
		start := time.Now()
		parent, stop := context.WithDeadline(t.Context(), start.Add(budget))
		defer stop()
		ctx, cancel := context.WithTimeout(parent, time.Second)
		defer cancel()

		repo := newWaitingRepo()
		free, err := NewService(repo).UsernameAvailable(ctx, "alice")
		if free || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("lookup: got (%t, %v), want false and context.DeadlineExceeded", free, err)
		}
		if elapsed := time.Since(start); elapsed != budget {
			t.Fatalf("virtual elapsed time = %v, want %v", elapsed, budget)
		}
		select {
		case <-repo.exited:
		default:
			t.Fatal("lookup did not finish in the repository")
		}
		t.Logf("virtual elapsed=%v, available=%t, err=%v", time.Since(start), free, err)
	})
}

// 内嵌 Store 复用查询方法，只替换 Create，在成功写入之后、返回 Service 之前取消。
type cancelAfterWriteRepo struct {
	*Store
	cancel context.CancelFunc
}

func (r *cancelAfterWriteRepo) Create(ctx context.Context, name string) (User, error) {
	u, err := r.Store.Create(ctx, name)
	if err == nil {
		r.cancel()
	}
	return u, err
}

func TestContextCommittedRegistration(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	store := NewStore()
	repo := &cancelAfterWriteRepo{Store: store, cancel: cancel}
	u, err := NewService(repo).Register(ctx, "alice")
	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("test did not trigger cancellation after the write")
	}
	if err != nil || u.ID == 0 || u.Username != "alice" {
		t.Fatalf("confirmed success must be preserved: got (%+v, %v)", u, err)
	}
	checkUser(t, store, u)
}

// 进阶白盒测试。记录第一次 Err() 读到的结果，再通知测试方。
// 一次性信号用于构造确切的取消顺序，实际业务不需要自定义 Context。
type firstCheckContext struct {
	context.Context
	once    sync.Once
	checked chan struct{}
}

func (c *firstCheckContext) Err() error {
	err := c.Context.Err()
	c.once.Do(func() { close(c.checked) })
	return err
}

func TestContextStoreRechecksAfterLock(t *testing.T) {
	store := NewStore()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	probe := &firstCheckContext{Context: ctx, checked: make(chan struct{})}
	result := make(chan error, 1)

	// 先持锁。让 Create 第一次读到 nil，随后取消，最后才允许它拿锁。
	store.mu.Lock()
	go func() {
		_, err := store.Create(probe, "alice")
		result <- err
	}()
	var missingCheck bool
	select {
	case <-probe.checked:
	case <-time.After(3 * time.Second):
		// 只防止遗漏入口检查时测试挂住。正确路径通过通道同步。
		missingCheck = true
	}
	cancel()
	store.mu.Unlock()
	err := <-result
	if missingCheck {
		t.Fatal("Create must check ctx.Err() before waiting for the lock")
	}
	if !errors.Is(err, context.Canceled) || len(store.List()) != 0 {
		t.Fatalf("want cancellation and no write, got err=%v users=%+v", err, store.List())
	}
	if u := mustCreate(t, store, "alice"); u.ID != 1 {
		t.Fatalf("unexpected ID after cancellation: %+v", u)
	}
}

func TestContextCancelBlockedSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		out := make(chan User)
		exited := make(chan struct{})
		go func() {
			defer close(exited)
			u := User{Username: "alice"}
			select {
			case out <- u:
			case <-ctx.Done():
				return
			}
		}()

		synctest.Wait()
		select {
		case <-exited:
			t.Fatal("sender exited before cancellation")
		default:
		}

		cancel()
		synctest.Wait()
		select {
		case <-exited:
		default:
			t.Fatal("sender did not exit after cancellation")
		}
	})
}
