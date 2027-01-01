package social

import (
	"context"
	"database/sql"
	"errors"
	"github.com/CxyDDUp/KnowFlow/internal/counter"
	"github.com/CxyDDUp/KnowFlow/internal/platform/outbox"
)

var Invalid = errors.New("invalid follow")

type Store struct {
	DB  *sql.DB
	IDs interface {
		Next(context.Context) (string, error)
	}
}

func (s Store) Follow(ctx context.Context, viewer, author string, active bool) error {
	if viewer == author {
		return Invalid
	}
	eid, err := s.IDs.Next(ctx)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM users WHERE id=?", author).Scan(&exists); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO follows(follower,author,updated_at) VALUES(?,?,UTC_TIMESTAMP(6))
 ON DUPLICATE KEY UPDATE version=version`, viewer, author)
	if err != nil {
		return err
	}
	var current bool
	var version int64
	err = tx.QueryRowContext(ctx, "SELECT active,version FROM follows WHERE follower=? AND author=? FOR UPDATE", viewer, author).Scan(&current, &version)
	if err != nil {
		return err
	}
	if current == active {
		return nil
	}
	_, err = tx.ExecContext(ctx, "UPDATE follows SET active=?,version=version+1,updated_at=UTC_TIMESTAMP(6) WHERE follower=? AND author=?", active, viewer, author)
	if err != nil {
		return err
	}
	err = outbox.Append(ctx, tx, outbox.Event{ID: eid, Aggregate: "follow", Key: viewer + ":" + author, Type: "follow.changed", Version: version + 1, Data: map[string]any{"user_id": viewer, "author_id": author, "active": active}})
	if err != nil {
		return err
	}
	return tx.Commit()
}

type User struct {
	ID     string `json:"id"`
	Name   string `json:"nickname"`
	Avatar string `json:"avatar"`
}
type Network struct {
	Followers int64  `json:"followers"`
	Following int64  `json:"following"`
	Items     []User `json:"items"`
}

func (s Store) Network(ctx context.Context, user, before string, fans bool) (Network, error) {
	n := Network{Items: []User{}}
	err := s.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM follows WHERE author=u.id AND active),
 (SELECT COUNT(*) FROM follows WHERE follower=u.id AND active) FROM users u WHERE id=?`, user).Scan(&n.Followers, &n.Following)
	if err != nil {
		return n, err
	}
	src, dst := "follower", "author"
	if fans {
		src, dst = dst, src
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT u.id,u.nickname,u.avatar FROM users u JOIN follows f ON u.id=f."+dst+" WHERE f."+src+"=? AND f.active AND u.id<? ORDER BY u.id DESC LIMIT 20", user, before)
	if err != nil {
		return n, err
	}
	defer rows.Close()
	for rows.Next() {
		var u User
		if err = rows.Scan(&u.ID, &u.Name, &u.Avatar); err != nil {
			return n, err
		}
		n.Items = append(n.Items, u)
	}
	return n, rows.Err()
}

type Publication struct {
	Counts counter.Value `json:"counts"`
	ID     string        `json:"id"`
	Author string        `json:"author_id"`
	Title  string        `json:"title"`
}

func (s Store) Publications(ctx context.Context, id, before string, following bool) ([]Publication, error) {
	filter := "a.author_id=?"
	if following {
		filter = "EXISTS(SELECT 1 FROM follows WHERE follower=? AND author=a.author_id AND active)"
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id,a.author_id,v.content->>'$.title' FROM articles a
 JOIN article_versions v ON v.article_id=a.id AND v.version=a.version
 WHERE a.state='published' AND `+filter+" AND a.id<? ORDER BY a.id DESC LIMIT 20", id, before)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Publication{}
	for rows.Next() {
		var p Publication
		if err = rows.Scan(&p.ID, &p.Author, &p.Title); err != nil {
			return nil, err
		}
		list = append(list, p)
	}
	return list, rows.Err()
}
