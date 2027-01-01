package identity

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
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
	name, err := Username(name)
	if err != nil {
		return false, err
	}

	_, err = s.repo.GetByUsername(ctx, name)
	switch {
	case err == nil:
		return false, nil
	case errors.Is(err, ErrUserNotFound):
		return true, nil
	default:
		return false, fmt.Errorf("check username: %w", err)
	}
}

var ErrUnavailable = errors.New("identity storage unavailable")

// Username preserves case and distinct Unicode sequences in both stores.
func Username(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 64 {
		return "", ErrInvalidUsername
	}
	return name, nil
}

func (s *Service) Register(ctx context.Context, name string) (User, error) {
	if err := ctx.Err(); err != nil {
		return User{}, err
	}
	name, err := Username(name)
	if err != nil {
		return User{}, err
	}
	user, err := s.repo.Create(ctx, name)
	if err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return user, nil
}
