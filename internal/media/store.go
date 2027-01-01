package media

import (
	"context"
	"database/sql"
	"io"
	"os"
	"strings"
)

type Store struct {
	DB  *sql.DB
	IDs interface {
		Next(context.Context) (string, error)
	}
	Objects Objects
}
type Ticket struct {
	ID   string `json:"id"`
	URL  string `json:"upload_url"`
	Path string `json:"path"`
}

const Path = "/api/v1/media/"

func (s Store) Issue(ctx context.Context, uid, article string, spec Spec) (Ticket, error) {
	if s.Objects == nil {
		return Ticket{}, Unavailable
	}
	spec.Digest = strings.ToLower(spec.Digest)
	if !spec.valid() {
		return Ticket{}, Invalid
	}
	id, err := s.IDs.Next(ctx)
	if err != nil {
		return Ticket{}, err
	}
	result, err := s.DB.ExecContext(ctx, `INSERT INTO media(id,article_id,owner_id,mime,bytes,digest,state,created_at,updated_at)
 SELECT ?,id,author_id,?,?,?,'pending',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)
 FROM articles WHERE id=? AND author_id=? AND state!='deleted'`, id, spec.MIME, spec.Size, spec.Digest, article, uid)
	if err != nil {
		return Ticket{}, err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return Ticket{}, sql.ErrNoRows
	}
	signed, err := s.Objects.Sign(ctx, "stage/"+id, spec.MIME)
	if err != nil {
		return Ticket{}, Unavailable
	}
	return Ticket{id, signed, Path + id}, nil
}

var slots = make(chan struct{}, 2)

func (s Store) Complete(ctx context.Context, uid, id string) error {
	if s.Objects == nil {
		return Unavailable
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	default:
		return Busy
	}
	var spec Spec
	var state string
	err := s.DB.QueryRowContext(ctx, "SELECT mime,bytes,digest,state FROM media WHERE id=? AND owner_id=?", id, uid).Scan(&spec.MIME, &spec.Size, &spec.Digest, &state)
	if err != nil {
		return err
	}
	if state == "ready" || state == "bound" {
		return nil
	}
	result, err := s.DB.ExecContext(ctx, `UPDATE media SET state='checking',updated_at=UTC_TIMESTAMP(6)
 WHERE id=? AND (state='pending' OR (state='checking' AND updated_at<UTC_TIMESTAMP()-INTERVAL 10 MINUTE))`, id)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return Busy
	}
	err = s.verify(ctx, id, spec)
	next := "ready"
	if err == Invalid {
		next = "invalid"
	} else if err != nil {
		next = "pending"
	}
	_, writeErr := s.DB.ExecContext(ctx, "UPDATE media SET state=?,updated_at=UTC_TIMESTAMP(6) WHERE id=? AND state='checking'", next, id)
	if writeErr != nil {
		return writeErr
	}
	return err
}

func (s Store) verify(ctx context.Context, id string, spec Spec) error {
	obj, err := s.Objects.Read(ctx, "stage/"+id)
	if err != nil {
		return Unavailable
	}
	defer obj.Close()
	f, err := os.CreateTemp("", "knowflow-check-*")
	if err != nil {
		return Unavailable
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = spec.verify(obj, f); err != nil {
		return err
	}
	if _, err = f.Seek(0, 0); err != nil {
		return Unavailable
	}
	if err = s.Objects.Write(ctx, "verified/"+id, spec, f); err != nil {
		return Unavailable
	}
	return nil
}

// Author access is explicit. Public reads always join the current live version.
func (s Store) Read(ctx context.Context, id, uid string) (io.ReadCloser, Spec, error) {
	var spec Spec
	query := `SELECT m.mime,m.bytes FROM media m JOIN articles a ON a.id=m.article_id
 WHERE m.id=? AND m.state IN ('ready','bound') AND `
	args := []any{id}
	if uid == "" {
		query += `a.state='published' AND EXISTS(SELECT 1 FROM media_refs r WHERE r.media_id=m.id AND r.version=a.version)`
	} else {
		query += "a.state!='deleted' AND m.owner_id=?"
		args = append(args, uid)
	}
	if err := s.DB.QueryRowContext(ctx, query, args...).Scan(&spec.MIME, &spec.Size); err != nil {
		return nil, spec, err
	}
	if s.Objects == nil {
		return nil, spec, Unavailable
	}
	obj, err := s.Objects.Read(ctx, "verified/"+id)
	if err != nil {
		return nil, spec, Unavailable
	}
	return obj, spec, nil
}
