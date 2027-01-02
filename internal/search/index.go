package search

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const alias = "knowflow-articles"

var (
	Unavailable = errors.New("search unavailable")
	Invalid     = errors.New("invalid search or expired cursor")
)

type Store struct {
	DB       *sql.DB
	Redis    *redis.Client
	Endpoint string
	apiKey   string
}

func Open(db *sql.DB, r *redis.Client) Store {
	return Store{db, r, strings.TrimSuffix(os.Getenv("KNOWFLOW_ES_URL"), "/"), os.Getenv("KNOWFLOW_ES_API_KEY")}
}

type obj = map[string]any

func (s Store) request(ctx context.Context, method, path string, body any, dest any) error {
	if s.Endpoint == "" {
		return Unavailable
	}
	var data io.Reader
	if raw, ok := body.([]byte); ok {
		data = bytes.NewReader(raw)
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		data = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.Endpoint+path, data)
	if err != nil {
		return Unavailable
	}
	req.Header.Set("Content-Type", "application/json")
	if s.apiKey != "" {
		req.Header.Set("Authorization", "ApiKey "+s.apiKey)
	}
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return Unavailable
	}
	defer res.Body.Close()
	if res.StatusCode == 409 && method == "PUT" && strings.Contains(path, "/_doc/") {
		return nil
	}
	if res.StatusCode == 404 && path == "/_search" {
		return Invalid
	}
	if res.StatusCode >= 300 {
		return Unavailable
	}
	if dest == nil {
		_, _ = io.Copy(io.Discard, res.Body)
		return nil
	}
	if json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(dest) != nil {
		return Unavailable
	}
	return nil
}

var mappings = json.RawMessage(`{"settings":{"number_of_shards":1,"number_of_replicas":0,"index.highlight.max_analyzed_offset":1100000},"mappings":{"dynamic":"strict","properties":{
"id":{"type":"keyword"},"version":{"type":"long"},"published":{"type":"boolean"},
"author_id":{"type":"keyword"},"published_at":{"type":"date_nanos"},
"title":{"type":"text","analyzer":"cjk"},"markdown":{"type":"text","analyzer":"cjk"},
"tags":{"type":"keyword","fields":{"text":{"type":"text","analyzer":"cjk"}}},
"heat":{"type":"long"}}}}`)

type Document struct {
	ID        string     `json:"id"`
	Version   int64      `json:"version"`
	Published bool       `json:"published"`
	Author    string     `json:"author_id,omitempty"`
	Time      *time.Time `json:"published_at,omitempty"`
	Title     string     `json:"title,omitempty"`
	Markdown  string     `json:"markdown,omitempty"`
	Tags      []string   `json:"tags,omitempty"`
	Heat      int64      `json:"heat"`
}
type reader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s Store) index(ctx context.Context, db reader, index, id string) error {
	var d Document
	var content []byte
	err := db.QueryRowContext(ctx, `SELECT a.id,a.version,a.state='published',a.author_id,a.published_at,v.content,
 (SELECT COUNT(*) FROM reactions r WHERE r.article_id=a.id AND active)*2+
 (SELECT COUNT(*) FROM comments m WHERE m.article_id=a.id AND m.deleted_at IS NULL)*3+
 (SELECT COUNT(*) FROM article_views w WHERE w.article_id=a.id)
 FROM articles a LEFT JOIN article_versions v ON v.article_id=a.id AND v.version=a.version WHERE a.id=?`, id).Scan(&d.ID, &d.Version, &d.Published, &d.Author, &d.Time, &content, &d.Heat)
	if err != nil {
		return err
	}
	if d.Version == 0 {
		return nil
	}
	if d.Published {
		var snapshot struct {
			Title, Markdown string
			Tags            []string
		}
		if err = json.Unmarshal(content, &snapshot); err != nil {
			return err
		}
		d.Title, d.Markdown, d.Tags = snapshot.Title, snapshot.Markdown, snapshot.Tags
	} else {
		d = Document{ID: id, Version: d.Version}
	}
	return s.request(ctx, "PUT", "/"+index+"/_doc/"+id+"?version_type=external_gte&version="+strconv.FormatInt(d.Version, 10), d, nil)
}

// Dual write while a replacement index is scanning the source table. Outdated
// snapshots cannot overwrite higher versions, including withdrawal tombstones.
func (s Store) Project(ctx context.Context, tx *sql.Tx, raw []byte) error {
	var e struct {
		Aggregate string `json:"aggregate"`
		Key       string `json:"key"`
		Data      struct {
			Article string `json:"article_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return err
	}
	id := e.Data.Article
	if e.Aggregate == "article" {
		id = e.Key
	}
	if id == "" {
		return nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT index_name FROM index_builds WHERE active FOR SHARE")
	if err != nil {
		return err
	}
	var targets []string
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		targets = append(targets, name)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, index := range append(targets, alias) {
		if err = s.index(ctx, tx, index, id); err != nil {
			return err
		}
	}
	return nil
}

func (s Store) Rebuild(ctx context.Context) error {
	target := alias + "-" + strings.ToLower(rand.Text())
	if err := s.request(ctx, "PUT", "/"+target, mappings, nil); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx, "INSERT INTO index_builds(index_name,started_at) VALUES(?,UTC_TIMESTAMP(6))", target); err != nil {
		return err
	}
	defer s.DB.ExecContext(context.Background(), "UPDATE index_builds SET active=0 WHERE index_name=?", target)
	rows, err := s.DB.QueryContext(ctx, "SELECT id FROM articles WHERE version>0 ORDER BY id")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return err
		}
		if err = s.index(ctx, s.DB, target, id); err != nil {
			return err
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = s.request(ctx, "POST", "/"+target+"/_refresh", nil, nil); err != nil {
		return err
	}
	actions := []obj{{"remove": obj{"index": alias + "-*", "alias": alias, "must_exist": false}}, {"add": obj{"index": target, "alias": alias}}}
	if err = s.request(ctx, "POST", "/_aliases", obj{"actions": actions}, nil); err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, "UPDATE index_builds SET active=0,completed_at=UTC_TIMESTAMP(6) WHERE index_name=?", target)
	return err
}
