package social

import (
	"context"
	"time"
)

type Notification struct {
	ID        string    `json:"id"`
	Actor     string    `json:"actor_id"`
	Name      string    `json:"nickname"`
	Kind      string    `json:"kind"`
	Time      time.Time `json:"created_at"`
	Seen      bool      `json:"read"`
	Available bool      `json:"available"`
	Article   string    `json:"article_id,omitempty"`
	Comment   string    `json:"comment_id,omitempty"`
	Title     string    `json:"title,omitempty"`
}

type Inbox struct {
	Through string         `json:"through"`
	Unread  int64          `json:"unread"`
	Items   []Notification `json:"items"`
}

func (s Store) Inbox(ctx context.Context, user, before string) (Inbox, error) {
	box := Inbox{Items: []Notification{}}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return box, err
	}
	defer tx.Rollback()
	if err = tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(id),0),COUNT(IF(seen,NULL,1)) FROM notifications WHERE recipient=?`, user).Scan(&box.Through, &box.Unread); err != nil {
		return box, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT n.id,n.actor,u.nickname,n.kind,n.created_at,n.seen,
 (n.article_id IS NULL OR (a.id IS NOT NULL AND (n.comment_id IS NULL OR c.id IS NOT NULL))),
 COALESCE(n.article_id,0),COALESCE(n.comment_id,0),COALESCE(v.content->>'$.title','')
 FROM notifications n JOIN users u ON n.actor=u.id
 LEFT JOIN articles a ON a.id=n.article_id AND a.state='published'
 LEFT JOIN article_versions v ON v.article_id=a.id AND v.version=a.version
 LEFT JOIN comments c ON c.id=n.comment_id AND c.deleted_at IS NULL
 WHERE n.recipient=? AND n.id<? ORDER BY n.id DESC LIMIT 20`, user, before)
	if err != nil {
		return box, err
	}
	defer rows.Close()
	for rows.Next() {
		var n Notification
		if err = rows.Scan(&n.ID, &n.Actor, &n.Name, &n.Kind, &n.Time, &n.Seen, &n.Available, &n.Article, &n.Comment, &n.Title); err != nil {
			return box, err
		}
		if !n.Available {
			n.Article = ""
			n.Comment = ""
			n.Title = ""
		}
		if n.Article == "0" {
			n.Article = ""
		}
		if n.Comment == "0" {
			n.Comment = ""
		}
		box.Items = append(box.Items, n)
	}
	return box, rows.Err()
}
func (s Store) Mark(ctx context.Context, user, id string, all bool) error {
	op := "="
	if all {
		op = "<="
	}
	_, err := s.DB.ExecContext(ctx, "UPDATE notifications SET seen=TRUE WHERE recipient=? AND id"+op+"? AND NOT seen", user, id)
	return err
}
