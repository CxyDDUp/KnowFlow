package outbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Notify projects only references. Titles and snippets are never embedded in
// the inbox. The unique key makes duplicate deliveries harmless.
func Notify(ctx context.Context, tx *sql.Tx, raw []byte) error {
	var e struct {
		ID      string    `json:"id"`
		Key     string    `json:"key"`
		Type    string    `json:"type"`
		Version int64     `json:"version"`
		Time    time.Time `json:"created_at"`
		Data    struct {
			User      string `json:"user_id"`
			Author    string `json:"author_id"`
			Recipient string `json:"recipient_id"`
			Article   string `json:"article_id"`
			Reply     string `json:"reply_to"`
			Active    bool   `json:"active"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return err
	}
	d := e.Data
	const insert = "INSERT INTO notifications(recipient,actor,event_id,kind,article_id,comment_id,created_at) "
	const dedup = " ON DUPLICATE KEY UPDATE event_id=notifications.event_id"
	var kind string
	var article, comment any
	actor, recipient := d.User, d.Author
	switch e.Type {
	case "article.published":
		if e.Version != 1 {
			return nil
		}
		_, err := tx.ExecContext(ctx, insert+`SELECT follower,author,?,'published',?,NULL,? FROM follows
 WHERE author=? AND active AND updated_at<=? ORDER BY follower`+dedup, e.ID, e.Key, e.Time, d.Author, e.Time)
		return err
	case "comment.created":
		actor, recipient = d.Author, d.Recipient
		article, comment = d.Article, e.Key
		kind = "comment"
		if d.Reply != "" {
			kind = "reply"
		}
	case "reaction.like":
		if !d.Active {
			return nil
		}
		kind, article = "like", d.Article
	case "follow.changed":
		if !d.Active {
			return nil
		}
		kind = "follow"
	default:
		return nil
	}
	if actor == recipient {
		return nil
	}
	_, err := tx.ExecContext(ctx, insert+"VALUES(?,?,?,?,?,?,?)"+dedup, recipient, actor, e.ID, kind, article, comment, e.Time)
	return err
}
