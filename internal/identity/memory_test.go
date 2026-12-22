package identity

import (
	"maps"
	"slices"
	"testing"
)

// TestMemoryUserSnapshot uses the helpers already in store_test.go.
func TestMemoryUserSnapshot(t *testing.T) {
	s := NewStore()
	original := mustCreate(t, s, "alice")
	u, err := s.GetByID(original.ID)
	if err != nil {
		t.Fatal(err)
	}

	p := &u
	p.Username = "preview"
	if u.Username != "preview" {
		t.Fatal("p should point to the local variable u")
	}
	checkUser(t, s, original)

	before := s.List()
	if len(before) != 1 {
		t.Fatalf("List returned %d users, want 1", len(before))
	}
	renamed, err := s.Rename(original.ID, "carol")
	if err != nil {
		t.Fatal(err)
	}
	checkUser(t, s, renamed)
	t.Logf("local=%s, old list=%s, store=%s", u.Username, before[0].Username, renamed.Username)
	if before[0].Username != "alice" || renamed.Username != "carol" {
		t.Fatal("a later rename must not rewrite an earlier result")
	}
}

func TestMemoryMapCopy(t *testing.T) {
	users := map[uint64]User{1: {ID: 1, Username: "alice"}}
	alias := users
	u := alias[1]
	u.Username = "bob"
	if users[1].Username != "alice" {
		t.Fatal("reading a User from the map should give a value copy")
	}
	alias[1] = u
	if users[1].Username != "bob" {
		t.Fatal("the two map variables refer to the same map")
	}

	independent := maps.Clone(users)
	delete(independent, 1)
	if _, ok := users[1]; !ok {
		t.Fatal("deleting from the cloned map affected the original")
	}
	t.Logf("after write-back: users=%v, alias=%v, cloned=%v", users, alias, independent)
}

func TestMemoryListViews(t *testing.T) {
	s := NewStore()
	first := mustCreate(t, s, "alice")
	second := mustCreate(t, s, "bob")
	all := s.List()
	if len(all) != 2 {
		t.Fatalf("List returned %d users, want 2", len(all))
	}

	page := all[:1]
	page[0].Username = "preview"
	if all[0].Username != "preview" {
		t.Fatal("a subslice still shares existing elements")
	}
	checkUser(t, s, first)
	checkUser(t, s, second)

	detached := slices.Clone(page)
	detached[0].Username = "local-only"
	if all[0].Username != "preview" {
		t.Fatal("writing a cloned User changed all")
	}
	t.Logf("store=%s, list=%s, page=%s, clone=%s",
		first.Username, all[0].Username, page[0].Username, detached[0].Username)
}

func TestMemoryAppendBoundary(t *testing.T) {
	// A slice literal fixes both len and cap at 2 in this example.
	a := []string{"alice", "bob"}
	p := a[:1]
	t.Logf("a[:1] before append: len=%d cap=%d", len(p), cap(p))
	p = append(p, "carol")
	t.Logf("after append: a=%v, p=%v", a, p)
	if a[1] != "carol" || &p[0] != &a[0] {
		t.Fatal("append within capacity should reuse the array")
	}

	b := []string{"alice", "bob"}
	q := b[:1:1]
	t.Logf("b[:1:1] before append: len=%d cap=%d", len(q), cap(q))
	q[0] = "preview"
	if b[0] != "preview" {
		t.Fatal("limiting capacity does not copy existing elements")
	}
	q = append(q, "carol")
	q[0] = "detached"
	t.Logf("after append and edit: b=%v, q=%v", b, q)
	if b[0] != "preview" || b[1] != "bob" || &q[0] == &b[0] {
		t.Fatal("append beyond capacity should allocate a new array")
	}
}

func TestMemoryNestedClone(t *testing.T) {
	// A hypothetical profile, kept separate from the real, comparable User.
	type profile struct {
		Username string
		Tags     []string
	}

	source := []profile{{Username: "alice", Tags: []string{"Go", "SQL"}}}
	shallow := slices.Clone(source)
	shallow[0].Username = "preview"
	shallow[0].Tags[0] = "Redis"
	if source[0].Username != "alice" || source[0].Tags[0] != "Redis" {
		t.Fatal("the outer struct is copied but its Tags array is shared")
	}

	isolated := slices.Clone(source)
	for i := range isolated {
		isolated[i].Tags = slices.Clone(isolated[i].Tags)
	}
	isolated[0].Tags[0] = "Kafka"
	if source[0].Tags[0] != "Redis" {
		t.Fatal("the separately cloned tags should be isolated")
	}
	t.Logf("source=%v, shallow=%v, isolated=%v", source, shallow, isolated)
}

// Both cases return a fresh []User and publish it to the same sink.
// This measures collection only. It excludes sorting, database calls and HTTP.
var memoryUsersSink []User

func BenchmarkUserCollection(b *testing.B) {
	src := make([]User, 1000)
	for i := range src {
		src[i] = User{ID: uint64(i + 1), Username: "sample"}
	}

	b.Run("Grow", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			var dst []User
			for _, u := range src {
				dst = append(dst, u)
			}
			memoryUsersSink = dst
		}
	})

	b.Run("Prealloc", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			dst := make([]User, 0, len(src))
			for _, u := range src {
				dst = append(dst, u)
			}
			memoryUsersSink = dst
		}
	})
}

func TestMemoryPreviewIsolation(t *testing.T) {
	s := NewStore()

	mustCreate(t, s, "alice")
	mustCreate(t, s, "bob")

	all := s.List()

	// TODO 1: 获取第一个用户作为独立的预览数据
	preview := slices.Clone(all[:1])

	// TODO 2: 修改预览用户的用户名
	preview[0].Username = "preview"

	// TODO 3: 追加临时用户 carol
	preview = append(preview, User{ID: 3, Username: "carol"})

	// 验证预览列表符合预期
	if len(preview) != 2 || preview[0].Username != "preview" || preview[1].Username != "carol" {
		t.Fatalf("unexpected preview: %+v", preview)
	}

	// TODO 4: 验证原始 all 没有被修改
	if len(all) != 2 || all[0].Username != "alice" || all[1].Username != "bob" {
		t.Fatalf("original all was modified: %+v", all)
	}

	// TODO 5: 验证 Store 中的数据没有被修改
	checkUser(t, s, User{ID: 1, Username: "alice"})
	checkUser(t, s, User{ID: 2, Username: "bob"})
}
