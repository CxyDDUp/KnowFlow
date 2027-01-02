package article

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/media"
	"github.com/CxyDDUp/KnowFlow/internal/platform/outbox"
	"github.com/go-sql-driver/mysql"
)

type IDs interface {
	Next(context.Context) (string, error)
}
type Store struct {
	Cache *DetailCache
	DB    *sql.DB
	IDs   IDs
}

type Result struct {
	ID       string    `json:"id"`
	Revision int64     `json:"revision"`
	Version  int64     `json:"version"`
	State    string    `json:"state"`
	SavedAt  time.Time `json:"saved_at"`
}

type Command struct {
	Operation string   `json:"operation_id"`
	Revision  int64    `json:"revision"`
	Content   *Content `json:"content,omitempty"`
	Source    int64    `json:"source_version,omitempty"`
	Confirm   bool     `json:"confirm,omitempty"`
}

func (in Command) valid() bool {
	return strings.TrimSpace(in.Operation) != "" && len(in.Operation) <= 80
}

func (s Store) Create(ctx context.Context, uid string, in Command) (Result, error) {
	if !in.valid() || in.Content == nil || in.Revision != 0 || in.Source != 0 || in.Confirm || in.Content.validate(false) != nil {
		return Result{}, Invalid
	}
	id, err := s.IDs.Next(ctx)
	if err != nil {
		return Result{}, err
	}
	data, err := json.Marshal(in.Content)
	if err != nil {
		return Result{}, err
	}
	digest := sha256.Sum256(data)
	now := time.Now().UTC().Truncate(time.Microsecond)
	_, err = s.DB.ExecContext(ctx, `INSERT INTO articles(id,author_id,create_key,create_digest,draft,revision,state,saved_at,created_at)
 VALUES(?,?,?,?,?,1,'draft',?,?)`, id, uid, in.Operation, digest[:], data, now, now)
	var e *mysql.MySQLError
	if errors.As(err, &e) && e.Number == 1062 {
		var old []byte
		err = s.DB.QueryRowContext(ctx, "SELECT id,create_digest,created_at FROM articles WHERE author_id=? AND create_key=?", uid, in.Operation).Scan(&id, &old, &now)
		if err == nil && !bytes.Equal(old, digest[:]) {
			return Result{}, Conflict
		}
	}
	return Result{id, 1, 0, "draft", now}, err
}

// Apply serializes all lifecycle changes for a single article. Check prior
// receipts before revision to make ambiguous commits safely retryable.
func (s Store) Apply(ctx context.Context, uid, id, action string, in Command) (Result, error) {
	if !in.valid() || in.Revision < 1 || (action == "save") != (in.Content != nil) ||
		(action == "restore") != (in.Source > 0) || (action == "delete") != in.Confirm {
		return Result{}, Invalid
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return Result{}, err
	}
	digest := sha256.Sum256(append(raw, action...))
	var eventID string
	if action != "save" {
		eventID, err = s.IDs.Next(ctx)
		if err != nil {
			return Result{}, err
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback()
	var data, old, receipt []byte
	r := Result{ID: id}
	err = tx.QueryRowContext(ctx, `SELECT draft,revision,version,state,saved_at FROM articles
 WHERE id=? AND author_id=? FOR UPDATE`, id, uid).Scan(&data, &r.Revision, &r.Version, &r.State, &r.SavedAt)
	if err != nil {
		return Result{}, err
	}
	err = tx.QueryRowContext(ctx, "SELECT digest,result FROM article_operations WHERE article_id=? AND operation_id=?", id, in.Operation).Scan(&old, &receipt)
	if err == nil {
		if !bytes.Equal(digest[:], old) {
			return Result{}, Conflict
		}
		err = json.Unmarshal(receipt, &r)
		return r, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Result{}, err
	}
	if r.State == "deleted" {
		return Result{}, sql.ErrNoRows
	}
	if r.Revision != in.Revision {
		return Result{}, Conflict
	}
	r.Revision++
	r.SavedAt = time.Now().UTC().Truncate(time.Microsecond)
	if action != "save" {
		r.Version++
	}
	var published any
	switch action {
	case "save":
		if in.Content.validate(false) != nil {
			return Result{}, Invalid
		}
		data, err = json.Marshal(in.Content)
		if err != nil {
			return Result{}, err
		}
	case "publish", "restore":
		if action == "restore" {
			err = tx.QueryRowContext(ctx, "SELECT content FROM article_versions WHERE article_id=? AND version=?", id, in.Source).Scan(&data)
			if err != nil {
				return Result{}, err
			}
		}
		var d Content
		if err = json.Unmarshal(data, &d); err != nil {
			return Result{}, err
		}
		if err = d.validate(true); err != nil {
			return Result{}, err
		}
		if r.State == "published" {
			var same bool
			err = tx.QueryRowContext(ctx, "SELECT content=CAST(? AS JSON) FROM article_versions WHERE article_id=? AND version=?", string(data), id, r.Version-1).Scan(&same)
			if err != nil {
				return Result{}, err
			}
			if same {
				return Result{}, Conflict
			}
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO article_versions VALUES(?,?,?,?)", id, r.Version, data, r.SavedAt)
		if err != nil {
			return Result{}, err
		}
		r.State = "published"
		published = r.SavedAt
	case "withdraw":
		if r.State != "published" {
			return Result{}, Conflict
		}
		r.State = "withdrawn"
	case "delete":
		if r.State == "published" {
			return Result{}, Conflict
		}
		r.State = "deleted"
		data = []byte("{}")
	default:
		return Result{}, Invalid
	}
	if action != "withdraw" {
		var content Content
		if err = json.Unmarshal(data, &content); err != nil {
			return Result{}, err
		}
		rendered, err := Render(content.Markdown)
		if err != nil {
			return Result{}, err
		}
		refs, err := media.References(rendered, content.Cover)
		if err != nil {
			return Result{}, err
		}
		var version int64
		if published != nil {
			version = r.Version
		}
		if err = media.Bind(ctx, tx, id, uid, version, refs, action == "delete"); err != nil {
			return Result{}, err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE articles SET draft=?,revision=?,version=?,state=?,saved_at=?,
 published_at=COALESCE(?,published_at) WHERE id=?`, data, r.Revision, r.Version, r.State, r.SavedAt, published, id)
	if err != nil {
		return Result{}, err
	}
	if action != "save" {
		err = outbox.Append(ctx, tx, outbox.Event{ID: eventID, Aggregate: "article", Key: id, Type: "article." + r.State, Version: r.Version, Data: map[string]string{"author_id": uid}})
		if err != nil {
			return Result{}, err
		}
	}
	receipt, err = json.Marshal(r)
	if err != nil {
		return Result{}, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO article_operations VALUES(?,?,?,?)", id, in.Operation, digest[:], receipt)
	if err != nil {
		return Result{}, err
	}
	return r, tx.Commit()
}
