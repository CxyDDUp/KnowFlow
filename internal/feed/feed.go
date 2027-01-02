package feed

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"github.com/CxyDDUp/KnowFlow/internal/counter"
	"github.com/CxyDDUp/KnowFlow/internal/platform/observe"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/distribution"
)

var Invalid = errors.New("invalid feed cursor")

type Store struct {
	Cache  *Cache
	DB     *sql.DB
	Config distribution.Config
}

type Cursor struct {
	Channel   string
	Viewer    string
	AsOf      time.Time
	Published time.Time
	ID        string
	Score     int64
}

func (c Cursor) String() string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}
func Parse(raw, channel, user string) (Cursor, error) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	cursor := Cursor{Channel: channel, Viewer: user, AsOf: now}
	if raw == "" {
		return cursor, nil
	}
	if len(raw) > 600 {
		return Cursor{}, Invalid
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(data, &cursor) != nil || cursor.Channel != channel || cursor.Viewer != user ||
		cursor.AsOf.After(now) || now.Sub(cursor.AsOf) > 30*time.Minute || cursor.Published.After(cursor.AsOf) || cursor.ID == "" {
		return Cursor{}, Invalid
	}
	return cursor, nil
}

type Card struct {
	Counts    *counter.Value `json:"counts,omitempty"`
	ID        string         `json:"id"`
	Author    string         `json:"author_id"`
	Nickname  string         `json:"nickname"`
	Version   int64          `json:"version"`
	Title     string         `json:"title"`
	Excerpt   string         `json:"excerpt"`
	Cover     string         `json:"cover"`
	Tags      []string       `json:"tags"`
	Published time.Time      `json:"published_at"`
	Score     int64          `json:"-"`
}
type Page struct {
	Items []Card    `json:"items"`
	Next  string    `json:"next,omitempty"`
	AsOf  time.Time `json:"as_of"`
}

func (s Store) List(ctx context.Context, c Cursor) (Page, error) {
	ctx, span := observe.Start(ctx, "mysql.feed.rank")
	defer span.End()
	p := Page{Items: []Card{}, AsOf: c.AsOf}
	query := "WITH options AS (SELECT CAST(? AS DATETIME(6)) AS moment), ranked AS (SELECT a.id,a.author_id,a.published_at,a.version,"
	args := []any{c.AsOf}
	if c.Channel == "hot" {
		// Freeze the seven-day window at the initial page timestamp. Derive
		// engagement from committed event deltas as of that instant.
		query += `CAST(FLOOR(1000000 * (1+
 (SELECT COUNT(*) FROM article_views w WHERE w.article_id=a.id AND w.created_at BETWEEN o.moment-INTERVAL 7 DAY AND o.moment)
 +3*(SELECT COUNT(*) FROM comments m WHERE m.article_id=a.id AND m.created_at BETWEEN o.moment-INTERVAL 7 DAY AND o.moment AND (m.deleted_at IS NULL OR m.deleted_at>o.moment))
 +2*(SELECT GREATEST(0,COALESCE(SUM(CAST(e.payload->>'$.data.delta' AS SIGNED)),0)) FROM outbox e WHERE e.aggregatetype='reaction' AND CAST(e.payload->>'$.data.article_id' AS SIGNED)=a.id AND e.created_at BETWEEN o.moment-INTERVAL 7 DAY AND o.moment))
 /POW(2+TIMESTAMPDIFF(HOUR,a.published_at,o.moment),0.65)) AS SIGNED)`
	} else {
		query += "0"
	}
	query += " AS score FROM articles a CROSS JOIN options o "
	if c.Channel == "following" {
		query += " JOIN follows f ON f.author=a.author_id AND f.follower=? AND f.active "
		args = append(args, c.Viewer)
		if s.Config.Mode != "pull" {
			query += " LEFT JOIN feed_entries fe ON fe.article_id=a.id AND fe.recipient=f.follower "
		}
	}
	query += " WHERE a.state='published' AND a.published_at<=o.moment"
	if c.Channel == "following" {
		query += " AND f.updated_at<=o.moment"
		if s.Config.Mode == "push" {
			query += " AND fe.article_id IS NOT NULL"
		}
		if s.Config.Mode == "hybrid" {
			query += " AND (fe.article_id IS NOT NULL OR (SELECT COUNT(*) FROM follows fx WHERE fx.author=a.author_id AND fx.active)>=?)"
			args = append(args, s.Config.Threshold)
		}
	}
	query += `) SELECT r.id,r.author_id,u.nickname,r.version,v.content->>'$.title',LEFT(v.content->>'$.markdown',180),v.content->>'$.cover',v.content->'$.tags',r.published_at,r.score
 FROM ranked r JOIN article_versions v ON r.id=v.article_id AND r.version=v.version JOIN users u ON u.id=r.author_id`
	if c.ID != "" {
		query += " WHERE (r.score,r.published_at,r.id)<(?,?,CAST(? AS SIGNED))"
		args = append(args, c.Score, c.Published, c.ID)
	}
	query += " ORDER BY r.score DESC,r.published_at DESC,r.id DESC LIMIT 21"
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(p.Items) == 20 {
			last := p.Items[19]
			c.Published, c.ID, c.Score = last.Published, last.ID, last.Score
			p.Next = c.String()
			break
		}
		var card Card
		var tags []byte
		if err = rows.Scan(&card.ID, &card.Author, &card.Nickname, &card.Version, &card.Title, &card.Excerpt, &card.Cover, &tags, &card.Published, &card.Score); err != nil {
			return p, err
		}
		if err = json.Unmarshal(tags, &card.Tags); err != nil {
			return p, err
		}
		p.Items = append(p.Items, card)
	}
	return p, rows.Err()
}
