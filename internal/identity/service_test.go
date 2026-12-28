package identity

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// repoSpy simulates storage outcomes and records every call.
type repoSpy struct {
	lookups   []string
	creates   []string
	lookupErr error
	createErr error
	created   User
}

func (r *repoSpy) GetByUsername(ctx context.Context, name string) (User, error) {
	r.lookups = append(r.lookups, name)
	if r.lookupErr != nil {
		return User{}, r.lookupErr
	}
	return User{ID: 7, Username: name}, nil
}

func (r *repoSpy) Create(ctx context.Context, name string) (User, error) {
	r.creates = append(r.creates, name)
	return r.created, r.createErr
}

var _ UserRepository = (*repoSpy)(nil)

func TestServiceAvailabilityWithStore(t *testing.T) {
	store := NewStore()
	svc := NewService(store)
	free, err := svc.UsernameAvailable(t.Context(), "alice")
	if err != nil || !free {
		t.Fatalf("unused name: got (%v, %v), want (true, nil)", free, err)
	}
	if _, err := store.Create(t.Context(), "alice"); err != nil {
		t.Fatal(err)
	}
	free, err = svc.UsernameAvailable(t.Context(), "alice")
	if err != nil || free {
		t.Fatalf("taken name: got (%v, %v), want (false, nil)", free, err)
	}
}

func TestServiceAvailabilityWrappedNotFound(t *testing.T) {
	repo := &repoSpy{lookupErr: fmt.Errorf("lookup: %w", ErrUserNotFound)}
	free, err := NewService(repo).UsernameAvailable(t.Context(), "  Alice  ")
	if err != nil || !free {
		t.Fatalf("wrapped ErrUserNotFound: got (%v, %v), want (true, nil)", free, err)
	}
	if len(repo.lookups) != 1 || repo.lookups[0] != "Alice" || len(repo.creates) != 0 {
		t.Fatalf("want one lookup for Alice and no writes, got %+v", repo)
	}
}

func TestServiceAvailabilityFailure(t *testing.T) {
	offline := errors.New("storage unavailable")
	repo := &repoSpy{lookupErr: offline}
	free, err := NewService(repo).UsernameAvailable(t.Context(), "alice")
	if free || !errors.Is(err, offline) {
		t.Fatalf("failure: got (%v, %v), want (false, wrapped storage error)", free, err)
	}
	if len(repo.lookups) != 1 || len(repo.creates) != 0 {
		t.Fatalf("want one lookup and no writes, got %+v", repo)
	}
}

func TestServiceAvailabilityBlank(t *testing.T) {
	repo := &repoSpy{}
	free, err := NewService(repo).UsernameAvailable(t.Context(), " \t ")
	if free || !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("blank name: got (%v, %v), want (false, ErrInvalidUsername)", free, err)
	}
	if len(repo.lookups)+len(repo.creates) != 0 {
		t.Fatalf("blank input reached storage: %+v", repo)
	}
}

func TestServiceRegisterWithStore(t *testing.T) {
	store := NewStore()
	svc := NewService(store)
	u, err := svc.Register(t.Context(), " Alice ")
	if err != nil || u.Username != "Alice" || u.ID == 0 {
		t.Fatalf("Register returned (%+v, %v)", u, err)
	}
	got, err := store.GetByUsername(t.Context(), "Alice")
	if err != nil || got != u {
		t.Fatalf("injected store returned (%+v, %v), want %+v", got, err, u)
	}
	if _, err := svc.Register(t.Context(), "Alice"); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate: got %v, want ErrUsernameTaken", err)
	}
}

func TestServiceRegisterOneWrite(t *testing.T) {
	want := User{ID: 42, Username: "Alice"}
	repo := &repoSpy{created: want}
	got, err := NewService(repo).Register(t.Context(), "  Alice  ")
	if err != nil || got != want {
		t.Fatalf("Register returned (%+v, %v), want %+v", got, err, want)
	}
	if len(repo.lookups) != 0 || len(repo.creates) != 1 || repo.creates[0] != "Alice" {
		t.Fatalf("want zero lookups and exactly one Create(Alice), got %+v", repo)
	}
}

func TestServiceRegisterBlank(t *testing.T) {
	repo := &repoSpy{}
	got, err := NewService(repo).Register(t.Context(), " \n ")
	if got != (User{}) || !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("blank name: got (%+v, %v), want empty User and ErrInvalidUsername", got, err)
	}
	if len(repo.lookups)+len(repo.creates) != 0 {
		t.Fatalf("blank input reached storage: %+v", repo)
	}
}

func TestServiceRegisterWriteFailure(t *testing.T) {
	offline := errors.New("storage unavailable")
	repo := &repoSpy{createErr: offline}
	got, err := NewService(repo).Register(t.Context(), "alice")
	if got != (User{}) || !errors.Is(err, offline) {
		t.Fatalf("write failure: got (%+v, %v), want empty User and original error chain", got, err)
	}
	if len(repo.lookups) != 0 || len(repo.creates) != 1 {
		t.Fatalf("want one write attempt without lookup or retry, got %+v", repo)
	}
}

// Deliberately sequential. This demonstrates a stale check, not goroutine safety.
func TestServiceRegisterAfterStaleCheck(t *testing.T) {
	store := NewStore()
	a := NewService(store)
	b := NewService(store)
	free, err := a.UsernameAvailable(t.Context(), "alice")
	if err != nil || !free {
		t.Fatalf("A expected a free name, got (%v, %v)", free, err)
	}
	winner, err := b.Register(t.Context(), "alice")
	if err != nil {
		t.Fatalf("B should register first: %v", err)
	}
	if _, err := a.Register(t.Context(), "alice"); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("A's earlier check must not reserve the name, got %v", err)
	}
	if users := store.List(); len(users) != 1 || users[0] != winner {
		t.Fatalf("unexpected final users: %+v", users)
	}
}

func TestServiceAvailabilityAfterDelete(t *testing.T) {

	store := NewStore()

	service := NewService(store)

	user := mustCreate(t, store, "alice")

	// 1. 使用 service 查询 alice 是否可用
	available, err := service.UsernameAvailable(t.Context(), "alice")

	// 2. 验证 alice 当前不可用
	if err != nil {
		t.Fatalf("unexpected error checking availability: %v", err)
	}
	if available {
		t.Fatalf("expected alice to be unavailable, but got available")
	}

	// 3. 直接调用 store.Delete(user.ID)
	if err := store.Delete(user.ID); err != nil {
		t.Fatalf("unexpected error deleting user: %v", err)
	}

	// 4. 再次使用原来的 service 查询 alice
	available, err = service.UsernameAvailable(t.Context(), "alice")

	// 5. 验证 alice 已经可以使用
	if err != nil {
		t.Fatalf("unexpected error checking availability after delete: %v", err)
	}
	if !available {
		t.Fatalf("expected alice to be available after delete, but got unavailable")
	}

}
