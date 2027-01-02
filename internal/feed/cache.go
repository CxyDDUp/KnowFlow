package feed

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CxyDDUp/KnowFlow/internal/platform/observe"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dgraph-io/ristretto/v2"
	"github.com/redis/go-redis/v9"
	"golang.org/x/sync/singleflight"
)

var Busy = errors.New("feed at capacity")

const channel = "kf:feed:invalidate"
const epochKey = "kf:feed:epoch"

type ref struct {
	ID      string
	Version int64
}
type listing struct {
	Refs []ref
	Next string
	AsOf time.Time
}
type Cache struct {
	redis   *redis.Client
	local   *ristretto.Cache[string, listing]
	sub     *redis.PubSub
	done    chan struct{}
	epoch   atomic.Uint64
	sources atomic.Uint64
	loads   singleflight.Group
	slots   chan struct{}
	mu      sync.Mutex
	hits    map[string][]time.Time
}

func NewCache(ctx context.Context, r *redis.Client) (*Cache, error) {
	local, err := ristretto.NewCache(&ristretto.Config[string, listing]{NumCounters: 10000, MaxCost: 8 << 20, BufferItems: 64})
	if err != nil {
		return nil, err
	}
	c := &Cache{redis: r, local: local, slots: make(chan struct{}, 16), hits: map[string][]time.Time{}, done: make(chan struct{})}
	c.sub = r.Subscribe(ctx, channel)
	go func() {
		defer close(c.done)
		for range c.sub.Channel() {
			c.epoch.Add(1)
		}
	}()
	return c, nil
}
func (c *Cache) Close() {
	c.sub.Close()
	<-c.done
	c.local.Close()
	slog.Info("feed.cache", "origin_queries", c.sources.Load())
}
func (c *Cache) Invalidate(ctx context.Context) {
	c.epoch.Add(1)
	pipe := c.redis.Pipeline()
	pipe.Incr(ctx, epochKey)
	pipe.Publish(ctx, channel, "changed")
	_, _ = pipe.Exec(ctx)
}
func (c *Cache) hot(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.hits) >= 4096 {
		clear(c.hits)
	}
	now := time.Now()
	times := c.hits[key]
	for len(times) > 0 && now.Sub(times[0]) > 5*time.Second {
		times = times[1:]
	}
	if len(times) >= 4 {
		times = times[1:]
	}
	times = append(times, now)
	c.hits[key] = times
	return len(times) >= 4
}
func (s Store) Cached(ctx context.Context, cur Cursor) (Page, error) {
	c := s.Cache
	if c == nil {
		return s.List(ctx, cur)
	}
	keyCur := cur
	if cur.ID == "" {
		keyCur.AsOf = time.Time{}
	}
	key := fmt.Sprintf("kf:feed:%s:%d:%x", s.Config.Mode, s.Config.Threshold, sha256.Sum256([]byte(keyCur.String())))
	hot := c.hot(key)
	localKey := fmt.Sprint(c.epoch.Load()) + key
	ch := c.loads.DoChan(localKey, func() (any, error) {
		select {
		case c.slots <- struct{}{}:
			defer func() { <-c.slots }()
		default:
			return Page{}, Busy
		}
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		var entry listing
		entry, found := c.local.Get(localKey)
		fromLocal := found
		epoch, err := c.redis.Get(work, epochKey).Result()
		online := err == nil || errors.Is(err, redis.Nil)
		remote := key + ":" + epoch
		if !found && online {
			if b, err := c.redis.Get(work, remote).Bytes(); err == nil && json.Unmarshal(b, &entry) == nil {
				found = true
			}
		}
		if found {
			if p, ok := s.resolve(work, cur, entry); ok {
				if hot && !fromLocal && len(entry.Refs) > 0 {
					c.local.SetWithTTL(localKey, entry, 2048, time.Second)
				}
				if fromLocal {
					observe.Cache("memory")
				} else {
					observe.Cache("redis")
				}
				return p, nil
			}
		}
		observe.Cache("mysql")
		c.sources.Add(1)
		p, err := s.List(work, cur)
		if err != nil || !online {
			return p, err
		}
		entry = listing{Next: p.Next, AsOf: p.AsOf}
		pipe := c.redis.Pipeline()
		for _, card := range p.Items {
			item := ref{card.ID, card.Version}
			entry.Refs = append(entry.Refs, item)
			data, _ := json.Marshal(card)
			pipe.Set(work, item.key(), data, 5*time.Minute+time.Duration(rand.IntN(60))*time.Second)
		}
		ttl := 2*time.Second + time.Duration(rand.IntN(500))*time.Millisecond
		if hot {
			ttl += time.Second
		}
		if len(p.Items) == 0 {
			ttl = 500 * time.Millisecond
		}
		data, _ := json.Marshal(entry)
		pipe.Set(work, remote, data, ttl)
		_, _ = pipe.Exec(work)
		if hot {
			c.local.SetWithTTL(localKey, entry, 2048, min(ttl, time.Second))
		}
		return p, nil
	})
	select {
	case <-ctx.Done():
		return Page{}, ctx.Err()
	case r := <-ch:
		if r.Err != nil {
			return Page{}, r.Err
		}
		return r.Val.(Page), nil
	}
}

func (r ref) key() string { return fmt.Sprintf("kf:card:%s:%d", r.ID, r.Version) }

// Every hit rechecks all IDs in one query. If any item no longer qualifies,
// the caller re-runs the original query to refill the page.
func (s Store) resolve(ctx context.Context, c Cursor, entry listing) (Page, bool) {
	p := Page{Next: entry.Next, AsOf: entry.AsOf, Items: []Card{}}
	if len(entry.Refs) == 0 {
		return p, true
	}
	if len(entry.Refs) > 20 {
		return p, false
	}
	args := make([]any, 0, len(entry.Refs)+1)
	keys := make([]string, 0, len(entry.Refs))
	for _, r := range entry.Refs {
		args = append(args, r.ID)
		keys = append(keys, r.key())
	}
	query := "SELECT a.id,a.version,u.nickname FROM articles a JOIN users u ON a.author_id=u.id WHERE a.state='published' AND a.id IN (" + strings.Repeat("?,", len(args)-1) + "?)"
	if c.Channel == "following" {
		query += " AND EXISTS(SELECT 1 FROM follows WHERE follower=? AND author=a.author_id AND active)"
		args = append(args, c.Viewer)
	}
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return p, false
	}
	defer rows.Close()
	authorized := map[ref]string{}
	for rows.Next() {
		var r ref
		var nickname string
		if rows.Scan(&r.ID, &r.Version, &nickname) != nil {
			return p, false
		}
		authorized[r] = nickname
	}
	if rows.Err() != nil || len(authorized) != len(keys) {
		return p, false
	}
	values, err := s.Cache.redis.MGet(ctx, keys...).Result()
	if err != nil {
		return p, false
	}
	for i, r := range entry.Refs {
		nickname, ok := authorized[r]
		raw, valid := values[i].(string)
		var card Card
		if !ok || !valid || json.Unmarshal([]byte(raw), &card) != nil || card.ID != r.ID || card.Version != r.Version {
			return p, false
		}
		card.Nickname = nickname
		p.Items = append(p.Items, card)
	}
	return p, true
}
