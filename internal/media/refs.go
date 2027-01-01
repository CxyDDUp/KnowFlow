package media

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Inspect rendered links so references in code blocks do not create bindings.
func References(rendered, cover string) (map[string]bool, error) {
	refs := map[string]bool{}
	add := func(target string, isCover bool) error {
		u, err := url.Parse(target)
		if err != nil || !strings.HasPrefix(u.Path, Path) {
			return nil
		}
		id := strings.TrimPrefix(u.Path, Path)
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 || strconv.FormatInt(n, 10) != id || target != Path+id {
			return Invalid
		}
		refs[id] = refs[id] || isCover
		if len(refs) > 100 {
			return Invalid
		}
		return nil
	}
	if err := add(cover, true); err != nil {
		return nil, err
	}
	z := html.NewTokenizer(strings.NewReader(rendered))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return refs, nil
		case html.StartTagToken, html.SelfClosingTagToken:
			for _, a := range z.Token().Attr {
				if a.Key == "href" || a.Key == "src" {
					if err := add(a.Val, false); err != nil {
						return nil, err
					}
				}
			}
		}
	}
}

// The caller holds the article lock. Version zero protects draft references.
// Historical bindings survive edits and withdrawals.
func Bind(ctx context.Context, tx *sql.Tx, article, uid string, version int64, refs map[string]bool, deleted bool) error {
	query := "DELETE r FROM media_refs r JOIN media m ON r.media_id=m.id WHERE m.article_id=?"
	if !deleted {
		query += " AND r.version=0"
	}
	if _, err := tx.ExecContext(ctx, query, article); err != nil {
		return err
	}
	for id, cover := range refs {
		var state, mime string
		err := tx.QueryRowContext(ctx, "SELECT state,mime FROM media WHERE id=? AND article_id=? AND owner_id=? FOR UPDATE", id, article, uid).Scan(&state, &mime)
		if errors.Is(err, sql.ErrNoRows) {
			if version > 0 {
				return Invalid
			}
			continue
		}
		if err != nil {
			return err
		}
		if version > 0 && ((state != "ready" && state != "bound") || cover && mime == "video/mp4") {
			return Invalid
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO media_refs VALUES(?,0)", id); err != nil {
			return err
		}
		if version > 0 {
			if _, err = tx.ExecContext(ctx, "INSERT INTO media_refs VALUES(?,?)", id, version); err != nil {
				return err
			}
			if _, err = tx.ExecContext(ctx, "UPDATE media SET state='bound' WHERE id=?", id); err != nil {
				return err
			}
		}
	}
	return nil
}

// Cleanup claims orphaned files before external I/O. A failed delete remains
// retryable, and a concurrent publication cannot rebind a deleting object.
func (s Store) Cleanup(ctx context.Context) (int, error) {
	if s.Objects == nil {
		return 0, Unavailable
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id,m.article_id FROM media m WHERE
 m.created_at<UTC_TIMESTAMP()-INTERVAL 24 HOUR AND m.state!='deleted'
 AND (m.state!='checking' OR m.updated_at<UTC_TIMESTAMP()-INTERVAL 10 MINUTE)
 AND (m.staged OR NOT EXISTS(SELECT 1 FROM media_refs r WHERE r.media_id=m.id))
 ORDER BY m.created_at LIMIT 200`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var items [][2]string
	for rows.Next() {
		var i [2]string
		if err = rows.Scan(&i[0], &i[1]); err != nil {
			return 0, err
		}
		items = append(items, i)
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}
	count := 0
	for _, i := range items {
		id := i[0]
		orphan, err := s.claim(ctx, id, i[1])
		if err != nil {
			return count, err
		}
		if s.Objects.Delete(ctx, "stage/"+id) != nil {
			return count, Unavailable
		}
		if orphan {
			if s.Objects.Delete(ctx, "verified/"+id) != nil {
				return count, Unavailable
			}
			count++
		}
		_, err = s.DB.ExecContext(ctx, "UPDATE media SET staged=0,state=IF(state='deleting','deleted',state) WHERE id=?", id)
		if err != nil {
			return count, err
		}
	}
	return count, nil
}
func (s Store) claim(ctx context.Context, id, article string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var locked string
	if err = tx.QueryRowContext(ctx, "SELECT id FROM articles WHERE id=? FOR UPDATE", article).Scan(&locked); err != nil {
		return false, err
	}
	var orphan bool
	err = tx.QueryRowContext(ctx, `SELECT NOT EXISTS(SELECT 1 FROM media_refs WHERE media_id=m.id)
 FROM media m WHERE id=? AND (state!='checking' OR updated_at<UTC_TIMESTAMP()-INTERVAL 10 MINUTE) FOR UPDATE`, id).Scan(&orphan)
	if err != nil {
		return false, err
	}
	if orphan {
		if _, err = tx.ExecContext(ctx, "UPDATE media SET state='deleting' WHERE id=?", id); err != nil {
			return false, err
		}
	}
	return orphan, tx.Commit()
}
