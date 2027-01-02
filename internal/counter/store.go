package counter

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"

	"github.com/CxyDDUp/KnowFlow/internal/platform/outbox"
	"github.com/go-sql-driver/mysql"
)

type Store struct {
	DB    *sql.DB
	Cache Cache
	IDs   interface {
		Next(context.Context) (string, error)
	}
}
type reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func fact(ctx context.Context, db reader, id string) (Value, error) {
	var v Value
	err := db.QueryRowContext(ctx, `SELECT
 (SELECT COUNT(*) FROM reactions WHERE article_id=? AND kind='like' AND active),
 (SELECT COUNT(*) FROM reactions WHERE article_id=? AND kind='favorite' AND active),
 (SELECT COUNT(*) FROM comments WHERE article_id=? AND deleted_at IS NULL),
 (SELECT COUNT(*) FROM article_views WHERE article_id=?)`, id, id, id, id).Scan(&v.Likes, &v.Favorites, &v.Comments, &v.Views)
	return v, err
}

// Get is called only for already authorized article IDs.
func (s Store) Get(ctx context.Context, id string) (Value, error) {
	if v, err := s.Cache.Read(ctx, id); err == nil {
		return v, nil
	}
	return fact(ctx, s.DB, id)
}

func (s Store) Visit(ctx context.Context, id, visit string, version int64) error {
	eid, err := s.IDs.Next(ctx)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var live int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM articles WHERE id=? AND state='published' AND version=? FOR SHARE", id, version).Scan(&live); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO article_views VALUES(?,?,UTC_TIMESTAMP(6))", id, visit)
	var e *mysql.MySQLError
	if errors.As(err, &e) && e.Number == 1062 {
		return nil
	}
	if err != nil {
		return err
	}
	err = outbox.Append(ctx, tx, outbox.Event{ID: eid, Aggregate: "view", Key: id, Type: "article.viewed", Version: version, Data: map[string]string{"article_id": id}})
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Project refreshes from canonical state under an article lock, so replay of a
// stale transition cannot move a counter or a user bit backwards.
func (s Store) Project(ctx context.Context, tx *sql.Tx, raw []byte) error {
	var e struct {
		Key  string `json:"key"`
		Type string `json:"type"`
		Data struct {
			Article string `json:"article_id"`
			User    string `json:"user_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return err
	}
	id := e.Data.Article
	// Publication events carry the article ID as the aggregate key. Create
	// the zero projection before the first view, preserving later facts on replay.
	if e.Type == "article.published" {
		id = e.Key
	}
	if id == "" {
		return nil
	}
	var locked string
	if err := tx.QueryRowContext(ctx, "SELECT id FROM articles WHERE id=? FOR UPDATE", id).Scan(&locked); err != nil {
		return err
	}
	v, err := fact(ctx, tx, id)
	if err != nil {
		slog.Error("counter.read_failed", "article_id", id)
		return err
	}
	var ordinal uint64
	var active bool
	var kind string
	if strings.HasPrefix(e.Type, "reaction.") {
		kind = strings.TrimPrefix(e.Type, "reaction.")
		ordinal, err = ensureOrdinal(ctx, tx, e.Data.User)
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, "SELECT active FROM reactions WHERE article_id=? AND user_id=? AND kind=?", id, e.Data.User, kind).Scan(&active)
		if err != nil {
			return err
		}
	}
	return s.Cache.write(ctx, id, v, kind, ordinal, active)
}

func ensureOrdinal(ctx context.Context, tx *sql.Tx, user string) (uint64, error) {
	var ordinal uint64
	err := tx.QueryRowContext(ctx, "SELECT ordinal FROM user_ordinals WHERE user_id=?", user).Scan(&ordinal)
	if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, "INSERT INTO user_ordinals(user_id) VALUES(?) ON DUPLICATE KEY UPDATE ordinal=ordinal", user)
		if err == nil {
			err = tx.QueryRowContext(ctx, "SELECT ordinal FROM user_ordinals WHERE user_id=?", user).Scan(&ordinal)
		}
	}
	return ordinal, err
}

// Batch fills public card totals without caching any per-viewer state.
func (s Store) Batch(ctx context.Context, ids []string) (map[string]Value, error) {
	totals := make(map[string]Value, len(ids))
	if len(ids) == 0 {
		return totals, nil
	}
	if !s.Cache.Hash {
		keys := make([]string, len(ids))
		for i, id := range ids {
			keys[i] = s.Cache.key(id)
		}
		values, err := s.Cache.R.MGet(ctx, keys...).Result()
		if err == nil {
			for i, x := range values {
				if raw, ok := x.(string); ok {
					if v, err := Decode([]byte(raw)); err == nil {
						totals[ids[i]] = v
					}
				}
			}
		}
	}
	var args []any
	for _, id := range ids {
		if _, ok := totals[id]; !ok {
			args = append(args, id)
		}
	}
	if len(args) == 0 {
		return totals, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT a.id,
 (SELECT COUNT(*) FROM reactions WHERE article_id=a.id AND kind='like' AND active),
 (SELECT COUNT(*) FROM reactions WHERE article_id=a.id AND kind='favorite' AND active),
 (SELECT COUNT(*) FROM comments WHERE article_id=a.id AND deleted_at IS NULL),
 (SELECT COUNT(*) FROM article_views WHERE article_id=a.id)
 FROM articles a WHERE a.state='published' AND a.id IN (`+strings.Repeat("?,", len(args)-1)+"?)", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var v Value
		if err = rows.Scan(&id, &v.Likes, &v.Favorites, &v.Comments, &v.Views); err != nil {
			return nil, err
		}
		totals[id] = v
	}
	return totals, rows.Err()
}
