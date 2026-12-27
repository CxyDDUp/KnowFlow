package identity

import (
	"errors"
	"fmt"
	"sync"
	"testing"
)

// TestLessonSplitCheck is a counterexample, not a test of Store.
// All shared accesses are locked. The two decisions are still both wrong
// as a pair because the check and its write use separate critical sections.
func TestLessonSplitCheck(t *testing.T) {
	var mu sync.Mutex
	var checked, done sync.WaitGroup
	var taken bool
	var successes int

	checked.Add(2)
	for range 2 {
		done.Go(func() {
			mu.Lock()
			free := !taken
			mu.Unlock()

			// Both have to read before either is allowed to write.
			// Never wait at this barrier while holding mu.
			checked.Done()
			checked.Wait()

			if free {
				mu.Lock()
				taken = true
				successes++
				mu.Unlock()
			}
		})
	}
	done.Wait()
	t.Logf("split check and write: %d successes for one name (deliberate counterexample)", successes)
	if successes != 2 {
		t.Fatalf("the counterexample should reproduce two successes, got %d", successes)
	}
}

// startTogether releases n tasks through one channel. It does not promise
// simultaneous CPU execution. The caller may inspect the results on return.
func startTogether(n int, work func(int)) {
	start := make(chan struct{})
	var ready, done sync.WaitGroup
	ready.Add(n)
	for i := range n {
		done.Go(func() {
			ready.Done()
			<-start
			work(i)
		})
	}
	ready.Wait()
	close(start)
	done.Wait()
}

func TestConcurrentRegisterSameName(t *testing.T) {
	const n = 1000
	store := NewStore()
	services := [2]*Service{NewService(store), NewService(store)}
	type result struct {
		user User
		err  error
	}
	// Only the parent reads after startTogether returns. Make room for all n sends.
	results := make(chan result, n)
	startTogether(n, func(i int) {
		u, err := services[i%2].Register("alice")
		results <- result{u, err}
	})
	close(results)

	var winner User
	var success, conflict, other int
	var firstErr error
	for r := range results {
		switch {
		case r.err == nil:
			success++
			winner = r.user
		case errors.Is(r.err, ErrUsernameTaken):
			conflict++
		default:
			other++
			if firstErr == nil {
				firstErr = r.err
			}
		}
	}

	users := store.List()
	t.Logf("success=%d conflict=%d other=%d users=%d", success, conflict, other, len(users))
	if success != 1 || conflict != n-1 || other != 0 {
		t.Fatalf("want one winner, %d conflicts and no other errors; first unexpected error: %v", n-1, firstErr)
	}
	if len(users) != 1 || winner.ID == 0 || winner.Username != "alice" || users[0] != winner {
		t.Fatalf("winner=%+v, users=%+v", winner, users)
	}
	checkUser(t, store, winner)
}

func TestConcurrentRegisterDistinctNames(t *testing.T) {
	const n = 128
	store := NewStore()
	svc := NewService(store)
	// Each task owns its own slot. No concurrent append or shared counter.
	users := make([]User, n)
	errs := make([]error, n)
	startTogether(n, func(i int) {
		users[i], errs[i] = svc.Register(fmt.Sprintf("member-%d", i))
	})

	seen := make(map[uint64]bool, n)
	for i, u := range users {
		if errs[i] != nil || u.Username != fmt.Sprintf("member-%d", i) || u.ID == 0 || seen[u.ID] {
			t.Fatalf("result %d: user=%+v err=%v duplicateID=%t", i, u, errs[i], seen[u.ID])
		}
		seen[u.ID] = true
		checkUser(t, store, u)
	}
	if got := len(store.List()); got != n {
		t.Fatalf("got %d users, want %d", got, n)
	}
}

func TestConcurrentReadRenameDelete(t *testing.T) {
	const n = 32
	store := NewStore()
	before := make([]User, n)
	for i := range n {
		before[i] = mustCreate(t, store, fmt.Sprintf("old-%d", i))
	}

	// One writer per user. Readers may observe any valid point in time.
	errs := make([]error, 2*n)
	startTogether(2*n, func(i int) {
		j := i % n
		old := before[j]
		name := fmt.Sprintf("new-%d", j)
		if i < n {
			updated, err := store.Rename(old.ID, name)
			if err != nil || updated.ID != old.ID || updated.Username != name {
				errs[i] = fmt.Errorf("rename %d: user=%+v err=%v", j, updated, err)
				return
			}
			if j%2 == 0 {
				errs[i] = store.Delete(old.ID)
			}
			return
		}

		for range 4 {
			u, err := store.GetByUsername(old.Username)
			if err == nil && u != old {
				errs[i] = fmt.Errorf("old name %q resolved to %+v", old.Username, u)
				return
			}
			if err != nil && !errors.Is(err, ErrUserNotFound) {
				errs[i] = fmt.Errorf("lookup: %w", err)
				return
			}
			u, err = store.GetByID(old.ID)
			if err == nil {
				if u.ID != old.ID || (u.Username != old.Username && u.Username != name) {
					errs[i] = fmt.Errorf("invalid ID lookup: %+v", u)
					return
				}
			} else if !errors.Is(err, ErrUserNotFound) || j%2 != 0 {
				errs[i] = fmt.Errorf("lookup ID %d: %w", old.ID, err)
				return
			}
			snapshot := store.List()
			for k := 1; k < len(snapshot); k++ {
				if snapshot[k-1].ID >= snapshot[k].ID {
					errs[i] = errors.New("snapshot has duplicate or unsorted IDs")
					return
				}
			}
		}
	})

	for i, err := range errs {
		if err != nil {
			t.Fatalf("task %d: %v", i, err)
		}
	}
	if got := len(store.List()); got != n/2 {
		t.Fatalf("got %d users, want %d", got, n/2)
	}
	for i, old := range before {
		name := fmt.Sprintf("new-%d", i)
		if _, err := store.GetByUsername(old.Username); !errors.Is(err, ErrUserNotFound) {
			t.Fatalf("old name %q must be absent, got %v", old.Username, err)
		}
		if i%2 == 0 {
			if _, err := store.GetByID(old.ID); !errors.Is(err, ErrUserNotFound) {
				t.Fatalf("deleted ID %d: %v", old.ID, err)
			}
			if _, err := store.GetByUsername(name); !errors.Is(err, ErrUserNotFound) {
				t.Fatalf("deleted name %q: %v", name, err)
			}
		} else {
			checkUser(t, store, User{ID: old.ID, Username: name})
		}
	}
}

func TestConcurrentRenameSameName(t *testing.T) {

	// 1. 初始化 Store
	store := NewStore()
	// 2. 创建 alice 和 bob
	alice := mustCreate(t, store, "alice")
	bob := mustCreate(t, store, "bob")

	// 3. 并发执行两个 Rename
	errs := make([]error, 2)
	startTogether(2, func(i int) {
		if i == 0 {
			_, errs[i] = store.Rename(alice.ID, "eve")
		} else {
			_, errs[i] = store.Rename(bob.ID, "eve")
		}
	})

	// 4. 收集执行结果
	for i, err := range errs {
		if err != nil {
			t.Fatalf("task %d: %v", i, err)
		}
	}

	// 5. 判断成功与失败数量
	successCount := 0
	for _, err := range errs {
		if err == nil {
			successCount++
		}
	}

	if successCount != 1 {
		t.Fatalf("expected one successful rename, got %d", successCount)
	}

	// 6. 检查最终用户数据和用户名索引
	users := store.List()
	if len(users) != 2 {
		t.Fatalf("expected 2 users after rename, got %d", len(users))
	}

	eveCount := 0
	for _, user := range users {
		if user.Username == "eve" {
			eveCount++
		}
	}

	if eveCount != 1 {
		t.Fatalf("expected exactly one user with username 'eve', got %d", eveCount)
	}
}
