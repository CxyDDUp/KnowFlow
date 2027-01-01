package comment

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/CxyDDUp/KnowFlow/internal/platform/outbox"
)

var (
	Invalid   = errors.New("invalid comment")
	Conflict  = errors.New("operation conflict")
	Forbidden = errors.New("not comment author")
)

type Store struct {
	DB  *sql.DB
	IDs interface {
		Next(context.Context) (string, error)
	}
}

type Input struct {
	Operation string `json:"operation_id"`
	Body      string `json:"body"`
	Reply     string `json:"reply_to"`
}
type Item struct {
	ID      string    `json:"id"`
	Author  string    `json:"author_id"`
	Root    string    `json:"root_id,omitempty"`
	Reply   string    `json:"reply_to,omitempty"`
	Target  string    `json:"reply_user,omitempty"`
	Body    string    `json:"body,omitempty"`
	Deleted bool      `json:"deleted"`
	Created time.Time `json:"created_at"`
}

func (s Store) Add(ctx context.Context, article, uid string, in Input) (string, error) {
	in.Body = strings.TrimSpace(in.Body)
	if n := utf8.RuneCountInString(in.Body); n < 1 || n > 2000 || strings.TrimSpace(in.Operation) == "" || len(in.Operation) > 80 {
		return "", Invalid
	}
	digest := sha256.Sum256([]byte(in.Reply + "\x00" + in.Body))
	id, err := s.IDs.Next(ctx)
	if err != nil {
		return "", err
	}
	eid, err := s.IDs.Next(ctx)
	if err != nil {
		return "", err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var recipient string
	err = tx.QueryRowContext(ctx, "SELECT author_id FROM articles WHERE id=? AND state='published' FOR UPDATE", article).Scan(&recipient)
	if err != nil {
		return "", err
	}
	var existing string
	var prior []byte
	err = tx.QueryRowContext(ctx, "SELECT id,digest FROM comments WHERE article_id=? AND author_id=? AND operation_id=?", article, uid, in.Operation).Scan(&existing, &prior)
	if err == nil {
		if !bytes.Equal(prior, digest[:]) {
			return "", Conflict
		}
		return existing, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	var root, reply, target any
	if in.Reply != "" {
		var thread string
		err = tx.QueryRowContext(ctx, "SELECT COALESCE(root_id,id),author_id FROM comments WHERE id=? AND article_id=? AND deleted_at IS NULL FOR SHARE", in.Reply, article).Scan(&thread, &recipient)
		if err != nil {
			return "", err
		}
		root, reply, target = thread, in.Reply, recipient
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO comments(id,article_id,author_id,operation_id,digest,root_id,reply_to,reply_user,body,created_at)
 VALUES(?,?,?,?,?,?,?,?,?,UTC_TIMESTAMP(6))`, id, article, uid, in.Operation, digest[:], root, reply, target, in.Body)
	if err != nil {
		return "", err
	}
	err = outbox.Append(ctx, tx, outbox.Event{ID: eid, Aggregate: "comment", Key: id, Version: 1, Type: "comment.created", Data: map[string]string{"article_id": article, "author_id": uid, "recipient_id": recipient, "reply_to": in.Reply}})
	if err != nil {
		return "", err
	}
	return id, tx.Commit()
}

func (s Store) Remove(ctx context.Context, article, id, uid string) error {
	eid, err := s.IDs.Next(ctx)
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active int
	if err = tx.QueryRowContext(ctx, "SELECT 1 FROM articles WHERE id=? AND state='published' FOR UPDATE", article).Scan(&active); err != nil {
		return err
	}
	var author string
	var deleted bool
	err = tx.QueryRowContext(ctx, "SELECT author_id,deleted_at IS NOT NULL FROM comments WHERE id=? AND article_id=? FOR UPDATE", id, article).Scan(&author, &deleted)
	if err != nil {
		return err
	}
	if author != uid {
		return Forbidden
	}
	if deleted {
		return nil
	}
	if _, err = tx.ExecContext(ctx, "UPDATE comments SET body=NULL,deleted_at=UTC_TIMESTAMP(6) WHERE id=?", id); err != nil {
		return err
	}
	err = outbox.Append(ctx, tx, outbox.Event{ID: eid, Aggregate: "comment", Key: id, Version: 2, Type: "comment.deleted", Data: map[string]string{"article_id": article, "author_id": uid}})
	if err != nil {
		return err
	}
	return tx.Commit()
}

type Page struct {
	Items []Item `json:"items"`
	Count int64  `json:"count"`
	Next  string `json:"next,omitempty"`
}

func (s Store) List(ctx context.Context, article, after string) (Page, error) {
	p := Page{Items: []Item{}}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return Page{}, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM comments c WHERE c.article_id=a.id AND deleted_at IS NULL)
 FROM articles a WHERE id=? AND state='published'`, article).Scan(&p.Count)
	if err != nil {
		return Page{}, err
	}
	var since time.Time
	if after != "" {
		if err = tx.QueryRowContext(ctx, "SELECT created_at FROM comments WHERE article_id=? AND id=?", article, after).Scan(&since); err != nil {
			return Page{}, err
		}
	} else {
		after = "0"
		since = time.Date(1000, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	rows, err := tx.QueryContext(ctx, `SELECT c.id,c.author_id,COALESCE(c.root_id,0),COALESCE(c.reply_to,0),COALESCE(c.reply_user,0),
 COALESCE(c.body,''),c.deleted_at IS NOT NULL,c.created_at FROM comments c
 WHERE c.article_id=? AND (c.created_at>? OR (c.created_at=? AND c.id>?))
 AND (c.deleted_at IS NULL OR EXISTS(SELECT 1 FROM comments r WHERE r.root_id=c.id AND r.deleted_at IS NULL)
 OR EXISTS(SELECT 1 FROM comments r WHERE r.reply_to=c.id AND r.deleted_at IS NULL))
 ORDER BY c.created_at,c.id LIMIT 21`, article, since, since, after)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(p.Items) == 20 {
			p.Next = p.Items[19].ID
			break
		}
		var i Item
		if err = rows.Scan(&i.ID, &i.Author, &i.Root, &i.Reply, &i.Target, &i.Body, &i.Deleted, &i.Created); err != nil {
			return Page{}, err
		}
		if i.Root == "0" {
			i.Root = ""
			i.Reply = ""
			i.Target = ""
		}
		p.Items = append(p.Items, i)
	}
	return p, rows.Err()
}
