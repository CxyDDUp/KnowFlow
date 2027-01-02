package article

import (
	"context"
	"encoding/json"
	"github.com/CxyDDUp/KnowFlow/internal/counter"
	"github.com/CxyDDUp/KnowFlow/internal/platform/observe"
	"github.com/dgraph-io/ristretto/v2"
	"strconv"
	"time"
)

type Detail struct {
	Counts   *counter.Value `json:"counts,omitempty"`
	ID       string         `json:"id"`
	Author   string         `json:"author_id"`
	State    string         `json:"state"`
	Version  int64          `json:"version"`
	Revision int64          `json:"revision,omitempty"`
	Content  Content        `json:"content"`
	HTML     string         `json:"html"`
	SavedAt  time.Time      `json:"saved_at"`
}

func (s Store) Read(ctx context.Context, id, owner string, version int64) (Detail, error) {
	ctx, span := observe.Start(ctx, "mysql.article.read")
	defer span.End()
	var d Detail
	var raw []byte
	var err error
	switch {
	case owner == "" && s.Cache != nil:
		if err = s.DB.QueryRowContext(ctx, "SELECT version FROM articles WHERE id=? AND state='published'", id).Scan(&d.Version); err != nil {
			return Detail{}, err
		}
		key := id + ":" + strconv.FormatInt(d.Version, 10)
		if hit, ok := s.Cache.Get(key); ok {
			observe.Detail("hit")
			return hit, nil
		}
		observe.Detail("miss")
		fallthrough
	case owner == "":
		err = s.DB.QueryRowContext(ctx, `SELECT a.author_id,a.state,v.version,v.content,v.published_at
 FROM articles a JOIN article_versions v ON v.article_id=a.id AND v.version=a.version
 WHERE a.id=? AND a.state='published'`, id).Scan(&d.Author, &d.State, &d.Version, &raw, &d.SavedAt)
	case version == 0:
		err = s.DB.QueryRowContext(ctx, `SELECT author_id,state,version,revision,draft,saved_at FROM articles
 WHERE id=? AND author_id=? AND state!='deleted'`, id, owner).Scan(&d.Author, &d.State, &d.Version, &d.Revision, &raw, &d.SavedAt)
	default:
		err = s.DB.QueryRowContext(ctx, `SELECT a.author_id,a.state,v.version,v.content,v.published_at
 FROM articles a JOIN article_versions v ON v.article_id=a.id
 WHERE a.id=? AND a.author_id=? AND a.state!='deleted' AND v.version=?`, id, owner, version).Scan(&d.Author, &d.State, &d.Version, &raw, &d.SavedAt)
	}
	if err != nil {
		return Detail{}, err
	}
	d.ID = id
	if err = json.Unmarshal(raw, &d.Content); err != nil {
		return Detail{}, err
	}
	d.HTML, err = Render(d.Content.Markdown)
	if err == nil && owner == "" && s.Cache != nil {
		s.Cache.SetWithTTL(id+":"+strconv.FormatInt(d.Version, 10), d, int64(len(raw)+len(d.HTML)+512), 5*time.Minute)
	}
	return d, err
}

type Summary struct {
	Result
	Title string `json:"title"`
}

func (s Store) List(ctx context.Context, uid, article, before string) ([]Summary, error) {
	query := `SELECT id,revision,version,state,saved_at,draft->>'$.title' FROM articles
 WHERE author_id=? AND state!='deleted' AND id<? ORDER BY id DESC LIMIT 20`
	args := []any{uid, before}
	if article != "" {
		var exists int
		err := s.DB.QueryRowContext(ctx, "SELECT 1 FROM articles WHERE id=? AND author_id=? AND state!='deleted'", article, uid).Scan(&exists)
		if err != nil {
			return nil, err
		}
		query = `SELECT a.id,0,v.version,a.state,v.published_at,v.content->>'$.title'
 FROM articles a JOIN article_versions v ON a.id=v.article_id
 WHERE a.author_id=? AND a.state!='deleted' AND v.version<? AND a.id=?
 ORDER BY v.version DESC LIMIT 20`
		args = append(args, article)
	}
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Summary{}
	for rows.Next() {
		var i Summary
		if err = rows.Scan(&i.ID, &i.Revision, &i.Version, &i.State, &i.SavedAt, &i.Title); err != nil {
			return nil, err
		}
		list = append(list, i)
	}
	return list, rows.Err()
}

// DetailCache only contains immutable published snapshots. Counts, viewer
// state and authorization are checked on every request outside this cache.
type DetailCache = ristretto.Cache[string, Detail]

func NewDetailCache() (*DetailCache, error) {
	return ristretto.NewCache(&ristretto.Config[string, Detail]{NumCounters: 100000, MaxCost: 32 << 20, BufferItems: 64})
}
