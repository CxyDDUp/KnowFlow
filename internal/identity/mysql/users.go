// Package mysql implements the identity repository without leaking SQL details
// to callers. The database unique key arbitrates concurrent creates.
package mysql

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/identity"
	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
	driver "github.com/go-sql-driver/mysql"
	"gorm.io/gorm"
)

type Users struct{ DB *gorm.DB }

var _ identity.UserRepository = Users{}

func (r Users) GetByUsername(ctx context.Context, name string) (identity.User, error) {
	name, err := identity.Username(name)
	if err != nil {
		return identity.User{}, err
	}
	var user identity.User
	err = r.DB.WithContext(ctx).Where("username = ?", name).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return identity.User{}, identity.ErrUserNotFound
	}
	if err != nil {
		return identity.User{}, mapError(ctx, err)
	}
	return user, nil
}

func (r Users) Create(ctx context.Context, name string) (identity.User, error) {
	name, err := identity.Username(name)
	if err != nil {
		return identity.User{}, err
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	u := identity.User{Username: name, CreatedAt: now, UpdatedAt: now}
	if err = r.DB.WithContext(ctx).Create(&u).Error; err != nil {
		var e *driver.MySQLError
		if errors.As(err, &e) && e.Number == 1062 && strings.Contains(e.Message, "uq_users_username") {
			return identity.User{}, identity.ErrUsernameTaken
		}
		return identity.User{}, mapError(ctx, err)
	}
	return u, nil
}

func mapError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if database.Unavailable(err) {
		return identity.ErrUnavailable
	}
	return err
}
