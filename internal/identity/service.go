package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// UserRepository describes the two operations needed by Service.
// A missing user returns ErrUserNotFound. A duplicate create returns ErrUsernameTaken.
type UserRepository interface {
	GetByUsername(ctx context.Context, name string) (User, error)
	Create(ctx context.Context, name string) (User, error)
}

// The compiler checks the existing in-memory implementation.
var _ UserRepository = (*Store)(nil)

type Service struct {
	repo UserRepository
}

func NewService(repo UserRepository) *Service {
	return &Service{repo: repo}
}

// UsernameAvailable is a point-in-time check. It never reserves a name.
func (s *Service) UsernameAvailable(ctx context.Context, name string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return false, ErrInvalidUsername
	}

	_, err := s.repo.GetByUsername(ctx, name)
	switch {
	case err == nil:
		return false, nil
	case errors.Is(err, ErrUserNotFound):
		return true, nil
	default:
		return false, fmt.Errorf("check username: %w", err)
	}
}

// // Register creates a username only. Credentials are outside this exercise.
// func (s *Service) Register(ctx context.Context, name string) (User, error) {

// 	// 1. 清除用户名首尾空白
// 	name = strings.TrimSpace(name)

// 	// 2. 检查用户名是否合法
// 	if name == "" {
// 		return User{}, ErrInvalidUsername
// 	}

// 	// 3. 调用仓库 Create 方法
// 	user, err := s.repo.Create(ctx, name)

// 	// 4. 包装错误并返回
// 	if err != nil {
// 		return User{}, fmt.Errorf("create user: %w", err)
// 	}

//		// 5. 返回创建成功的用户
//		return user, nil
//	}
func (s *Service) Register(
	ctx context.Context,
	name string,
) (User, error) {

	if err := ctx.Err(); err != nil {
		return User{}, err
	}

	name = strings.TrimSpace(name)

	if name == "" {
		return User{}, ErrInvalidUsername
	}

	user, err := s.repo.Create(ctx, name)

	if err != nil {
		return User{}, fmt.Errorf(
			"create user: %w", err,
		)
	}

	return user, nil
}
