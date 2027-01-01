package distribution

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"strconv"
)

type Config struct {
	Mode      string
	Threshold int
}

func Load() (Config, error) {
	c := Config{Mode: os.Getenv("KNOWFLOW_FEED_MODE"), Threshold: 1000}
	if c.Mode == "" {
		c.Mode = "hybrid"
	}
	if c.Mode != "push" && c.Mode != "pull" && c.Mode != "hybrid" {
		return c, errors.New("invalid feed mode")
	}
	if val := os.Getenv("KNOWFLOW_FEED_THRESHOLD"); val != "" {
		n, err := strconv.Atoi(val)
		if err != nil || n <= 0 {
			return c, errors.New("invalid feed threshold")
		}
		c.Threshold = n
	}
	return c, nil
}
func (c Config) Project(ctx context.Context, tx *sql.Tx, raw []byte) error {
	if c.Mode == "pull" {
		return nil
	}
	var e struct {
		Aggregate string `json:"aggregate"`
		Key       string `json:"key"`
		Data      struct {
			Author string `json:"author_id"`
			User   string `json:"user_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return err
	}
	if e.Aggregate != "article" && e.Aggregate != "follow" {
		return nil
	}
	author := e.Data.Author
	var fans int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM follows WHERE author=? AND active", author).Scan(&fans); err != nil {
		return err
	}
	if c.Mode == "hybrid" && fans >= c.Threshold {
		_, err := tx.ExecContext(ctx, "DELETE FROM feed_entries WHERE author_id=?", author)
		return err
	}
	// Rebuild the affected slice from current state. Crossing back below the
	// threshold requires filling the author's entire distribution.
	var selector string
	args := []any{author}
	if e.Aggregate == "article" {
		if _, err := tx.ExecContext(ctx, "DELETE FROM feed_entries WHERE article_id=?", e.Key); err != nil {
			return err
		}
		selector = " AND a.id=?"
		args = append(args, e.Key)
	} else {
		if _, err := tx.ExecContext(ctx, "DELETE FROM feed_entries WHERE recipient=? AND author_id=?", e.Data.User, author); err != nil {
			return err
		}
		if c.Mode != "hybrid" || fans != c.Threshold-1 {
			selector = " AND f.follower=?"
			args = append(args, e.Data.User)
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO feed_entries(recipient,article_id,author_id,published_at)
 SELECT f.follower,a.id,a.author_id,a.published_at FROM follows f JOIN articles a ON a.author_id=f.author
 WHERE f.author=? AND f.active AND a.state='published'`+selector+" ON DUPLICATE KEY UPDATE published_at=a.published_at", args...)
	return err
}
