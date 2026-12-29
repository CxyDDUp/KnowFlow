package identity

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync/atomic"
	"testing"
	"time"
)

// 固定旧改名测试的时钟，继续比较完整的 User。时间推进另有专项测试。
func newFixedRenameStore() *Store {
	at := time.Date(2026, 12, 28, 1, 30, 0, 0, time.UTC)
	return NewStoreWithDeps(StoreDeps{Now: func() time.Time { return at }})
}

func TestStoreDepsDefaults(t *testing.T) {
	for _, s := range []*Store{NewStore(), NewStoreWithDeps(StoreDeps{})} {
		a := mustCreate(t, s, "alice")
		b := mustCreate(t, s, "bob")
		if a.ID != 1 || b.ID != 2 {
			t.Fatalf("each store should start at 1: %+v, %+v", a, b)
		}
		for _, u := range []User{a, b} {
			if u.CreatedAt.IsZero() || u.CreatedAt.Location() != time.UTC || u.CreatedAt != u.UpdatedAt {
				t.Fatalf("want matching, nonzero UTC timestamps: %+v", u)
			}
			checkUser(t, s, u)
		}
	}
}

func TestStoreDepsRegisterAndRename(t *testing.T) {
	// 北京时间 09:30 与 UTC 01:30 是同一时刻。时钟只在这里手动前进。
	current := time.Date(2026, 12, 28, 9, 30, 0, 0, time.FixedZone("UTC+8", 8*3600))
	created := current.UTC()
	var idCalls, clockCalls int
	s := NewStoreWithDeps(StoreDeps{
		NextID: func(last uint64) (uint64, error) {
			idCalls++
			return last + 100, nil
		},
		Now: func() time.Time {
			clockCalls++
			return current
		},
	})
	u, err := NewService(s).Register(t.Context(), "  alice  ")
	want := User{ID: 100, Username: "alice", CreatedAt: created, UpdatedAt: created}
	if err != nil || u != want || idCalls != 1 || clockCalls != 1 {
		t.Fatalf("register: got %+v, err=%v, id calls=%d, clock calls=%d", u, err, idCalls, clockCalls)
	}
	checkUser(t, s, want)
	current = current.Add(10 * time.Minute)
	renamed, err := s.Rename(u.ID, " carol ")
	want.Username = "carol"
	want.UpdatedAt = current.UTC()
	if err != nil || renamed != want || idCalls != 1 || clockCalls != 2 {
		t.Fatalf("rename: got %+v, err=%v, id calls=%d, clock calls=%d", renamed, err, idCalls, clockCalls)
	}
	checkUser(t, s, want)
	b := mustCreate(t, s, "bob")
	if b.ID != 200 || b.CreatedAt != current.UTC() || b.UpdatedAt != b.CreatedAt {
		t.Fatalf("second registration: %+v", b)
	}
	t.Logf("id=%d name=%s created=%s updated=%s next=%d", renamed.ID, renamed.Username,
		renamed.CreatedAt.Format(time.RFC3339), renamed.UpdatedAt.Format(time.RFC3339), b.ID)
}

func TestStoreDepsRejectedAndNoOp(t *testing.T) {
	ctx := t.Context()
	var ids, clocks int
	s := NewStoreWithDeps(StoreDeps{
		NextID: func(last uint64) (uint64, error) {
			ids++
			return last + 1, nil
		},
		Now: func() time.Time {
			clocks++
			return time.Unix(int64(clocks), 0)
		},
	})
	a := mustCreate(t, s, "alice")
	b := mustCreate(t, s, "bob")
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Create(canceled, "carol"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled create: %v", err)
	}
	if _, err := s.Create(ctx, " "); !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("blank name: %v", err)
	}
	if _, err := s.Create(ctx, " alice "); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate username: %v", err)
	}
	if _, err := s.Rename(a.ID, "bob"); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("rename conflict: %v", err)
	}
	if got, err := s.Rename(a.ID, " alice "); err != nil || got != a {
		t.Fatalf("no-op rename changed user: %+v, %v", got, err)
	}
	checkUser(t, s, a)
	checkUser(t, s, b)
	if ids != 2 || clocks != 2 || len(s.List()) != 2 {
		t.Fatalf("unexpected side effects: id calls=%d, clock calls=%d, users=%+v", ids, clocks, s.List())
	}
}

func TestStoreDepsIDFailureAndRetry(t *testing.T) {
	unavailable := errors.New("ID generator unavailable")
	fail := true
	clockCalls := 0
	s := NewStoreWithDeps(StoreDeps{
		NextID: func(last uint64) (uint64, error) {
			if fail {
				return 999, unavailable
			}
			return last + 1, nil
		},
		Now: func() time.Time {
			clockCalls++
			return time.Unix(1, 0)
		},
	})
	svc := NewService(s)
	ctx := t.Context()
	if got, err := svc.Register(ctx, "alice"); got != (User{}) || !errors.Is(err, unavailable) {
		t.Fatalf("want empty user and original error chain: %+v, %v", got, err)
	}
	if len(s.List()) != 0 || clockCalls != 0 {
		t.Fatalf("failed allocation touched store or clock: users=%+v calls=%d", s.List(), clockCalls)
	}
	if free, err := svc.UsernameAvailable(ctx, "alice"); err != nil || !free {
		t.Fatalf("failed registration reserved name: free=%v err=%v", free, err)
	}
	fail = false
	u, err := svc.Register(ctx, "alice")
	if err != nil || u.ID != 1 || clockCalls != 1 {
		t.Fatalf("retry: user=%+v, err=%v, clock calls=%d", u, err, clockCalls)
	}
	checkUser(t, s, u)
}

func TestStoreDepsRejectInvalidIDs(t *testing.T) {
	ctx := t.Context()
	var candidate uint64
	s := NewStoreWithDeps(StoreDeps{
		NextID: func(uint64) (uint64, error) { return candidate, nil },
	})
	reject := func(id uint64) {
		t.Helper()
		candidate = id
		if u, err := s.Create(ctx, "bob"); u != (User{}) || !errors.Is(err, ErrInvalidID) {
			t.Fatalf("candidate %d: got %+v, %v, want ErrInvalidID", id, u, err)
		}
		if _, err := s.GetByUsername(ctx, "bob"); !errors.Is(err, ErrUserNotFound) {
			t.Fatalf("rejected ID left a username behind: %v", err)
		}
	}
	reject(0)
	candidate = 100
	a := mustCreate(t, s, "alice")
	reject(100)
	reject(42)
	checkUser(t, s, a)
	if err := s.Delete(a.ID); err != nil {
		t.Fatal(err)
	}
	reject(100)
	candidate = 250
	b := mustCreate(t, s, "bob")
	if b.ID != 250 || len(s.List()) != 1 {
		t.Fatalf("want only bob with ID 250, got %+v", s.List())
	}
	checkUser(t, s, b)
}

func TestStoreDepsIDExhaustion(t *testing.T) {
	last, err := nextSequentialID(math.MaxUint64 - 1)
	if err != nil || last != math.MaxUint64 {
		t.Fatalf("last valid ID: %d, %v", last, err)
	}
	if _, err := nextSequentialID(last); !errors.Is(err, ErrIDExhausted) {
		t.Fatalf("must not wrap around to zero: %v", err)
	}
}

func TestStoreDepsCancelBeforeCommit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := NewStoreWithDeps(StoreDeps{
		Now: func() time.Time {
			cancel() // 在读时钟时精确触发取消，下一次注册使用另外的 ctx。
			return time.Unix(1, 0)
		},
	})
	if u, err := s.Create(ctx, "alice"); u != (User{}) || !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation before mutation, got %+v, %v", u, err)
	}
	if len(s.List()) != 0 {
		t.Fatalf("user persisted after cancellation: %+v", s.List())
	}
	if u := mustCreate(t, s, "alice"); u.ID != 1 {
		t.Fatalf("cancellation advanced lastID: %+v", u)
	}
}

func TestStoreDepsClockRollback(t *testing.T) {
	now := time.Date(2026, 12, 28, 1, 30, 0, 0, time.UTC)
	s := NewStoreWithDeps(StoreDeps{Now: func() time.Time { return now }})
	u := mustCreate(t, s, "alice")
	now = now.Add(time.Hour)
	first, err := s.Rename(u.ID, "bob")
	if err != nil || first.UpdatedAt != now {
		t.Fatalf("first rename: %+v, %v", first, err)
	}
	now = now.Add(-30 * time.Minute)
	got, err := s.Rename(u.ID, "carol")
	want := first
	want.Username = "carol"
	if err != nil || got != want {
		t.Fatalf("clock rollback: got %+v, %v, want %+v", got, err, want)
	}
	checkUser(t, s, want)
}

func TestStoreDepsConcurrentRegistration(t *testing.T) {
	const names, attempts = 32, 256
	ctx := t.Context()
	fixed := time.Date(2026, 12, 28, 1, 30, 0, 0, time.UTC)
	var ids, clocks atomic.Int64
	s := NewStoreWithDeps(StoreDeps{
		NextID: func(last uint64) (uint64, error) {
			ids.Add(1)
			return last + 10, nil
		},
		Now: func() time.Time {
			clocks.Add(1)
			return fixed
		},
	})
	services := [2]*Service{NewService(s), NewService(s)}
	users := make([]User, attempts)
	errs := make([]error, attempts)
	startTogether(attempts, func(i int) {
		name := fmt.Sprintf("member-%d", i%names)
		users[i], errs[i] = services[(i/names)%2].Register(ctx, name)
	})
	var success, conflict int
	for i, err := range errs {
		switch {
		case err == nil:
			success++
			if users[i].Username != fmt.Sprintf("member-%d", i%names) {
				t.Fatalf("unexpected result %d: %+v", i, users[i])
			}
			checkUser(t, s, users[i])
		case errors.Is(err, ErrUsernameTaken):
			conflict++
		default:
			t.Fatalf("unexpected error %d: %v", i, err)
		}
	}
	all := s.List()
	if success != names || conflict != attempts-names || len(all) != names || ids.Load() != names || clocks.Load() != names {
		t.Fatalf("success=%d conflict=%d users=%d id calls=%d clock calls=%d", success, conflict, len(all), ids.Load(), clocks.Load())
	}
	for i, u := range all {
		if u.ID != uint64((i+1)*10) || u.CreatedAt != fixed || u.UpdatedAt != fixed {
			t.Fatalf("unexpected user at %d: %+v", i, u)
		}
	}
	t.Logf("success=%d conflict=%d users=%d id calls=%d clock calls=%d", success, conflict, len(all), ids.Load(), clocks.Load())
}
