// Package identity manages KnowFlow users in memory.
package identity

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidUsername = errors.New(
		"username cannot be blank",
	)

	ErrUsernameTaken = errors.New(
		"username is already taken",
	)

	ErrUserNotFound = errors.New(
		"user not found",
	)

	ErrInvalidID = errors.New(
		"user ID must exceed the last assigned ID",
	)

	ErrIDExhausted = errors.New(
		"user ID sequence exhausted",
	)
)

type User struct {
	ID        uint64
	Username  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

type StoreDeps struct {
	NextID func(last uint64) (uint64, error)
	Now    func() time.Time
}

// Store supports concurrent use. Construct it with NewStore and do not copy it.
type Store struct {
	mu           sync.RWMutex
	deps         StoreDeps
	lastID       uint64
	byID         map[uint64]User
	idByUsername map[string]uint64
}

func nextSequentialID(
	last uint64,
) (uint64, error) {

	if last == math.MaxUint64 {
		return 0, ErrIDExhausted
	}

	return last + 1, nil
}

func NewStore() *Store {
	return NewStoreWithDeps(StoreDeps{})
}

func NewStoreWithDeps(deps StoreDeps) *Store {

	if deps.NextID == nil {
		deps.NextID = nextSequentialID
	}

	if deps.Now == nil {
		deps.Now = time.Now
	}

	return &Store{
		deps:         deps,
		byID:         make(map[uint64]User),
		idByUsername: make(map[string]uint64),
	}
}

func (s *Store) Create(
	ctx context.Context,
	name string,
) (User, error) {

	// 1. 检查请求是否取消
	if err := ctx.Err(); err != nil {
		return User{}, err
	}

	// 2. 校验用户名
	name = strings.TrimSpace(name)

	if name == "" {
		return User{}, ErrInvalidUsername
	}

	// 3. 获取写锁
	s.mu.Lock()
	defer s.mu.Unlock()

	// 4. 等待锁之后再次检查取消
	if err := ctx.Err(); err != nil {
		return User{}, err
	}

	// 5. 判断用户名是否重复
	if _, exists := s.idByUsername[name]; exists {
		return User{}, ErrUsernameTaken
	}

	// 6. 通过注入的函数生成 ID
	id, err := s.deps.NextID(s.lastID)

	if err != nil {
		return User{}, fmt.Errorf(
			"generate user ID: %w", err,
		)
	}

	// 7. 校验生成的 ID
	if id <= s.lastID {
		return User{}, ErrInvalidID
	}

	// 8. 获取当前时间
	now := s.deps.Now().UTC()

	// 9. 实际修改数据前确认请求仍然有效
	if err := ctx.Err(); err != nil {
		return User{}, err
	}

	// 10. 创建用户
	u := User{
		ID:        id,
		Username:  name,
		CreatedAt: now,
		UpdatedAt: now,
	}

	// 11. 同时更新编号和两个索引
	s.lastID = id
	s.byID[id] = u
	s.idByUsername[name] = id

	return u, nil
}

// func (s *Store) GetByID(id uint64) (User, error) {
// 	u, ok := s.byID[id]
// 	if !ok {
// 		return User{}, ErrUserNotFound
// 	}
// 	return u, nil
// }

func (s *Store) GetByID(id uint64) (User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.getByIDLocked(id)
}

func (s *Store) getByIDLocked(id uint64) (User, error) {
	u, ok := s.byID[id]
	if !ok {
		return User{}, ErrUserNotFound
	}
	return u, nil
}

func (s *Store) GetByUsername(ctx context.Context, name string) (User, error) {
	if err := ctx.Err(); err != nil {
		return User{}, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return User{}, ErrInvalidUsername
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return User{}, err
	}
	id, ok := s.idByUsername[name]
	if !ok {
		return User{}, ErrUserNotFound
	}
	return s.getByIDLocked(id)
}

// 把id位置的用户重命名为name。返回新的用户记录。
func (s *Store) Rename(id uint64, name string) (User, error) {
	// TODO 1: 先做所有检查，再同步更新用户名索引和用户记录。
	// 1. 检查 id 是否存在。
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.getByIDLocked(id) //这里u只是一个user的副本，修改u不会影响s.byID[id]，所以需要在后面重新赋值

	if err != nil {
		return User{}, err
	}
	// 2. 检查 name 是否有效（非空、非重复）。
	name = strings.TrimSpace(name)
	// 2.1 name 不能为空
	if name == "" {
		return User{}, ErrInvalidUsername
	}
	// 2.2 name 不能重复
	if u.Username == name {
		return u, nil
	}
	// 2.3 新的name 不能已经存在于其他用户
	if _, exists := s.idByUsername[name]; exists {
		return User{}, ErrUsernameTaken
	}
	now := s.deps.Now().UTC()

	if now.After(u.UpdatedAt) {
		u.UpdatedAt = now
	}

	// 3. 删除旧用户名索引
	delete(s.idByUsername, u.Username)

	// 4. 更新用户记录
	u.Username = name
	s.byID[id] = u

	// 5. 添加新用户名索引
	s.idByUsername[name] = id

	return u, nil
}

func (s *Store) Delete(id uint64) error {
	// TODO 2: 从 ID 找到旧用户名，再删除两边的记录。保留 nextID。
	// 查询用户
	s.mu.Lock()
	defer s.mu.Unlock()
	u, err := s.getByIDLocked(id)
	if err != nil {
		return err
	}
	// 判断用户是否存在（因为getByID已经检查过）
	//if _, exists := s.byID[id]; !exists {
	//	return ErrUserNotFound
	//}
	// 删除byID中的用户记录
	delete(s.byID, id)
	// 删除idByUsername中的用户记录
	delete(s.idByUsername, u.Username)

	return nil
}

// 当用户数量很大时候 复制期间 其他写请求可能持续等待
// func (s *Store) List() []User {
// 	// TODO 3: 创建结果切片，收集所有用户，按 ID 从小到大排序。
// 	// 1. 创建 Slice，并预分配容量
// 	s.mu.RLock()
// 	defer s.mu.RUnlock()
// 	users := make([]User, 0, len(s.byID))

// 	// 2. 遍历 Map
// 	// 3. 将用户放入 Slice
// 	for _, user := range s.byID {
// 		users = append(users, user)
// 	}

// 	// 4. 按照 ID 升序排序
// 	sort.Slice(users, func(i, j int) bool {
// 		return users[i].ID < users[j].ID
// 	})

// 	// 5. 返回用户列表

//		return users
//	}
func (s *Store) snapshot() []User {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// 复制全部用户
	users := make([]User, 0, len(s.byID))
	for _, user := range s.byID {
		users = append(users, user)
	}
	return users
}

func (s *Store) List() []User {

	users := s.snapshot()

	// 排序
	sort.Slice(users, func(i, j int) bool {
		return users[i].ID < users[j].ID
	})
	return users
}
