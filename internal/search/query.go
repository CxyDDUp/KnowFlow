package search

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"
)

type Query struct {
	Text, Tag, Rank string
	Suggest         bool
}
type cursor struct {
	Query Query
	PIT   string
	After json.RawMessage
}

type Result struct {
	Document
	Nickname  string              `json:"nickname"`
	Highlight map[string][]string `json:"highlight,omitempty"`
}
type Page struct {
	Items []Result `json:"items"`
	Next  string   `json:"next,omitempty"`
}

type hit struct {
	Source    Document            `json:"_source"`
	Highlight map[string][]string `json:"highlight"`
	Sort      json.RawMessage     `json:"sort"`
}

func (q Query) body(c cursor) obj {
	filters := []any{obj{"term": obj{"published": true}}}
	if q.Tag != "" {
		filters = append(filters, obj{"term": obj{"tags": q.Tag}})
	}
	match := obj{"multi_match": obj{"query": q.Text, "fields": []string{"title^4", "tags.text^2", "markdown"}}}
	if q.Suggest {
		match = obj{"match_phrase_prefix": obj{"title": q.Text}}
	}
	if q.Text == "" {
		match = obj{"match_all": obj{}}
	}
	query := obj{"bool": obj{"filter": filters, "must": match}}
	if q.Rank == "boost" || q.Rank == "decay" {
		functions := []obj{{"field_value_factor": obj{"field": "heat", "modifier": "log1p", "factor": 0.2, "missing": 0}}}
		if q.Rank == "decay" {
			functions = append(functions, obj{"gauss": obj{"published_at": obj{"origin": "now", "scale": "7d"}}})
		}
		query = obj{"function_score": obj{"query": query, "functions": functions, "score_mode": "sum", "boost_mode": "sum"}}
	}
	sort := []any{obj{"_score": "desc"}, obj{"id": "asc"}}
	if q.Rank == "hot" {
		sort = []any{obj{"heat": "desc"}, obj{"_score": "desc"}, obj{"id": "asc"}}
	}
	body := obj{"size": 24, "track_total_hits": false, "_source": obj{"excludes": []string{"markdown"}}, "pit": obj{"id": c.PIT, "keep_alive": "2m"}, "query": query, "sort": sort,
		"highlight": obj{"encoder": "html", "pre_tags": []string{"<mark>"}, "post_tags": []string{"</mark>"}, "fields": obj{"title": obj{}, "markdown": obj{"fragment_size": 120, "number_of_fragments": 1, "no_match_size": 100}}}}
	if len(c.After) > 0 {
		body["search_after"] = c.After
	}
	return body
}

func (s Store) Search(ctx context.Context, q Query, key string) (Page, error) {
	p := Page{Items: []Result{}}
	q.Text = strings.TrimSpace(q.Text)
	if q.Rank == "" {
		q.Rank = "bm25"
	}
	if (q.Text == "" && q.Tag == "") || utf8.RuneCountInString(q.Text) > 120 || utf8.RuneCountInString(q.Tag) > 64 || len(key) > 100 {
		return p, Invalid
	}
	switch q.Rank {
	case "bm25", "boost", "decay", "hot":
	default:
		return p, Invalid
	}
	c := cursor{Query: q}
	if key == "" {
		var response struct {
			ID string `json:"id"`
		}
		if err := s.request(ctx, "POST", "/"+alias+"/_pit?keep_alive=2m", nil, &response); err != nil {
			return p, err
		}
		c.PIT = response.ID
	} else {
		data, err := s.Redis.Get(ctx, "kf:pit:"+url.QueryEscape(key)).Bytes()
		if errors.Is(err, redis.Nil) {
			return p, Invalid
		}
		if err != nil {
			return p, Unavailable
		}
		if json.Unmarshal(data, &c) != nil || c.Query != q {
			return p, Invalid
		}
	}
	limit := 20
	if q.Suggest {
		limit = 8
	}
	for {
		var result struct {
			PIT      string               `json:"pit_id"`
			TimedOut bool                 `json:"timed_out"`
			Shards   struct{ Failed int } `json:"_shards"`
			Hits     struct {
				List []hit `json:"hits"`
			} `json:"hits"`
		}
		if err := s.request(ctx, "POST", "/_search", q.body(c), &result); err != nil {
			return p, err
		}
		if result.TimedOut || result.Shards.Failed > 0 {
			return p, Unavailable
		}
		if result.PIT != "" {
			c.PIT = result.PIT
		}
		if len(result.Hits.List) == 0 {
			break
		}
		for _, h := range result.Hits.List {
			d := h.Source
			var nickname string
			err := s.DB.QueryRowContext(ctx, `SELECT u.nickname FROM articles a JOIN users u ON u.id=a.author_id
 WHERE a.id=? AND a.version=? AND a.state='published'`, d.ID, d.Version).Scan(&nickname)
			if errors.Is(err, sql.ErrNoRows) {
				c.After = h.Sort
				continue
			}
			if err != nil {
				return p, err
			}
			if len(p.Items) == limit {
				if q.Suggest {
					break
				}
				p.Next = rand.Text()
				data, err := json.Marshal(c)
				if err != nil || s.Redis.Set(ctx, "kf:pit:"+p.Next, data, 110*time.Second).Err() != nil {
					return Page{}, Unavailable
				}
				return p, nil
			}
			p.Items = append(p.Items, Result{d, nickname, h.Highlight})
			c.After = h.Sort
		}
		if len(result.Hits.List) < 24 || q.Suggest && len(p.Items) == limit {
			break
		}
	}
	_ = s.request(ctx, "DELETE", "/_pit", obj{"id": c.PIT}, nil)
	return p, nil
}
