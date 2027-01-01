// Package account owns persistent credentials and revocable device sessions.
package account

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/CxyDDUp/KnowFlow/internal/identity"
	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/argon2"
)

var (
	ErrPassword = errors.New("invalid password")
	ErrAuth     = errors.New("authentication required")
	ErrSessions = errors.New("session store unavailable")
	// Bound peak memory even when many clients log in simultaneously.
	slots = make(chan struct{}, 4)
)

type Accounts struct{ DB *sql.DB }
type Profile struct {
	ID       string    `json:"id"`
	Username string    `json:"username"`
	Nickname string    `json:"nickname"`
	Avatar   string    `json:"avatar"`
	Bio      string    `json:"bio"`
	Created  time.Time `json:"created_at"`
}

func acquire(ctx context.Context) error {
	select {
	case slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Version 1 encodes one version byte, a 16-byte salt and 32-byte Argon2id output.
func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
}

func (a Accounts) Register(ctx context.Context, name, password, confirm string) (Profile, error) {
	name, err := identity.Username(name)
	if err != nil {
		return Profile{}, err
	}
	if n := utf8.RuneCountInString(password); n < 10 || n > 128 || password != confirm {
		return Profile{}, ErrPassword
	}
	if err = acquire(ctx); err != nil {
		return Profile{}, err
	}
	defer func() { <-slots }()
	// Avoid hashing a queue of duplicates. The unique constraint remains authoritative.
	var used bool
	if err = a.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM users WHERE username=?)", name).Scan(&used); err != nil {
		return Profile{}, err
	}
	if used {
		return Profile{}, identity.ErrUsernameTaken
	}
	hash := make([]byte, 17, 49)
	hash[0] = 1
	rand.Read(hash[1:])
	hash = append(hash, derive(password, hash[1:])...)
	now := time.Now().UTC().Truncate(time.Microsecond)
	result, err := a.DB.ExecContext(ctx, "INSERT INTO users(username,password_hash,nickname,created_at,updated_at) VALUES(?,?,?,?,?)", name, hash, name, now, now)
	if err != nil {
		var e *mysql.MySQLError
		if errors.As(err, &e) && e.Number == 1062 {
			return Profile{}, identity.ErrUsernameTaken
		}
		return Profile{}, err
	}
	id, err := result.LastInsertId()
	return Profile{ID: strconv.FormatInt(id, 10), Username: name, Nickname: name, Created: now}, err
}

func (a Accounts) Authenticate(ctx context.Context, name, password string) (string, error) {
	name, err := identity.Username(name)
	if err != nil {
		return "", ErrAuth
	}
	var id string
	var hash []byte
	err = a.DB.QueryRowContext(ctx, "SELECT id,password_hash FROM users WHERE username=?", name).Scan(&id, &hash)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	valid := len(hash) == 49 && hash[0] == 1
	if !valid {
		hash = make([]byte, 49)
	}
	if err = acquire(ctx); err != nil {
		return "", err
	}
	defer func() { <-slots }()
	if subtle.ConstantTimeCompare(derive(password, hash[1:17]), hash[17:]) != 1 || !valid {
		return "", ErrAuth
	}
	return id, nil
}

func (a Accounts) Profile(ctx context.Context, id string) (Profile, error) {
	var p Profile
	err := a.DB.QueryRowContext(ctx, "SELECT id,username,nickname,avatar,bio,created_at FROM users WHERE id=?", id).Scan(&p.ID, &p.Username, &p.Nickname, &p.Avatar, &p.Bio, &p.Created)
	return p, err
}

func (a Accounts) Edit(ctx context.Context, id string, nickname, avatar, bio *string) error {
	_, err := a.DB.ExecContext(ctx, "UPDATE users SET nickname=COALESCE(?,nickname),avatar=COALESCE(?,avatar),bio=COALESCE(?,bio),updated_at=UTC_TIMESTAMP(6) WHERE id=?", nickname, avatar, bio, id)
	return err
}
