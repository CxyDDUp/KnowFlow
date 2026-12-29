package identity

import (
	"errors"
	"testing"
)

func mustCreate(t *testing.T, s *Store, name string) User {
	t.Helper()
	u, err := s.Create(t.Context(), name)
	if err != nil {
		t.Fatalf("Create(%q): %v", name, err)
	}
	return u
}

// The same user must be reachable through BOTH indexes.
func checkUser(t *testing.T, s *Store, want User) {
	t.Helper()
	if got, err := s.GetByID(want.ID); err != nil || got != want {
		t.Fatalf("GetByID(%d) = %+v, %v; want %+v", want.ID, got, err, want)
	}
	if got, err := s.GetByUsername(t.Context(), want.Username); err != nil || got != want {
		t.Fatalf("GetByUsername(%q) = %+v, %v; want %+v", want.Username, got, err, want)
	}
}

func TestCreateAndLookup(t *testing.T) {
	s := NewStore()
	a := mustCreate(t, s, "  alice  ")
	b := mustCreate(t, s, "bob")
	if a.ID != 1 || b.ID != 2 || a.Username != "alice" || b.Username != "bob" {
		t.Fatalf("unexpected users: %+v, %+v", a, b)
	}
	checkUser(t, s, a)
	checkUser(t, s, b)
	if got, err := s.GetByUsername(t.Context(), " alice "); err != nil || got != a {
		t.Fatalf("lookup with spaces: %+v, %v; want %+v", got, err, a)
	}
}

func TestCreateValidation(t *testing.T) {
	s := NewStore()
	a := mustCreate(t, s, "alice")
	if _, err := s.Create(t.Context(), " \t "); !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("blank username: got %v, want ErrInvalidUsername", err)
	}
	if _, err := s.Create(t.Context(), " alice "); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("duplicate username: got %v, want ErrUsernameTaken", err)
	}
	upper := mustCreate(t, s, "Alice")
	if upper.ID == a.ID {
		t.Fatal("different case-sensitive names received the same ID")
	}
	checkUser(t, s, a)
	checkUser(t, s, upper)
}

func TestLookupMissingAndSeparateStores(t *testing.T) {
	s := NewStore()
	a := mustCreate(t, s, "alice")
	other := NewStore()
	if _, err := other.GetByID(a.ID); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("unknown ID: got %v, want ErrUserNotFound", err)
	}
	if _, err := other.GetByUsername(t.Context(), "alice"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("unknown name: got %v, want ErrUserNotFound", err)
	}
	if _, err := s.GetByUsername(t.Context(), "   "); !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("blank name: got %v, want ErrInvalidUsername", err)
	}
	checkUser(t, s, a)
}

func TestRenameUpdatesBothIndexes(t *testing.T) {
	s := newFixedRenameStore()
	a := mustCreate(t, s, "alice")
	want := a
	want.Username = "carol"
	got, err := s.Rename(a.ID, " carol ")
	if err != nil || got != want {
		t.Fatalf("Rename: got %+v, %v; want %+v", got, err, want)
	}
	checkUser(t, s, want)
	if _, err := s.GetByUsername(t.Context(), "alice"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("old name still resolves: %v", err)
	}
	replacement := mustCreate(t, s, "alice")
	if replacement.ID == a.ID {
		t.Fatal("renaming a user must not release their ID")
	}
	checkUser(t, s, replacement)
	checkUser(t, s, want)
}

func TestRenameFailurePreservesBothUsers(t *testing.T) {
	s := NewStore()
	a := mustCreate(t, s, "alice")
	b := mustCreate(t, s, "bob")
	if _, err := s.Rename(a.ID, " bob "); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("taken name: got %v, want ErrUsernameTaken", err)
	}
	checkUser(t, s, a)
	checkUser(t, s, b)
	if _, err := s.Rename(a.ID, "   "); !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("blank name: got %v, want ErrInvalidUsername", err)
	}
	if _, err := s.Rename(999, "new"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("missing ID: got %v, want ErrUserNotFound", err)
	}
	checkUser(t, s, a)
	checkUser(t, s, b)
}

func TestRenameSameName(t *testing.T) {
	s := NewStore()
	a := mustCreate(t, s, "alice")
	if got, err := s.Rename(a.ID, " alice "); err != nil || got != a {
		t.Fatalf("same name: got %+v, %v; want %+v without error", got, err, a)
	}
	checkUser(t, s, a)
}

func TestDeleteFreesOnlyTheName(t *testing.T) {
	s := NewStore()
	a := mustCreate(t, s, "alice")
	b := mustCreate(t, s, "bob")
	if err := s.Delete(a.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := s.GetByID(a.ID); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("deleted ID: got %v, want ErrUserNotFound", err)
	}
	if _, err := s.GetByUsername(t.Context(), "alice"); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("deleted name: got %v, want ErrUserNotFound", err)
	}
	if err := s.Delete(a.ID); !errors.Is(err, ErrUserNotFound) {
		t.Fatalf("second delete: got %v, want ErrUserNotFound", err)
	}
	c := mustCreate(t, s, "alice")
	if c.ID <= b.ID {
		t.Fatalf("new user ID %d must be greater than %d", c.ID, b.ID)
	}
	checkUser(t, s, b)
	checkUser(t, s, c)
}

func TestListSortedAndIndependent(t *testing.T) {
	s := NewStore()
	if got := s.List(); len(got) != 0 {
		t.Fatalf("new store: got %v, want no users", got)
	}
	want := []User{
		mustCreate(t, s, "zoe"),
		mustCreate(t, s, "alice"),
		mustCreate(t, s, "bob"),
	}
	for n := 0; n < 20; n++ {
		got := s.List()
		if len(got) != len(want) {
			t.Fatalf("List returned %d users, want %d", len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("List must be ordered by ID: got %v, want %v", got, want)
			}
		}
		got[0].Username = "changed-outside"
		checkUser(t, s, want[0])
	}
}

func TestLifecycle(t *testing.T) {
	s := NewStore()
	a := mustCreate(t, s, "alice")
	b := mustCreate(t, s, "bob")
	updated, err := s.Rename(a.ID, "carol")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(updated.ID); err != nil {
		t.Fatal(err)
	}
	c := mustCreate(t, s, "carol")
	if got := s.List(); len(got) != 2 || got[0] != b || got[1] != c {
		t.Fatalf("after rename, delete and re-registration: got %v, want [%v %v]", got, b, c)
	}
}
