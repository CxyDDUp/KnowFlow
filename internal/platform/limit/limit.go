// Package limit enforces shared token buckets using Redis server time.
package limit

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

var take = redis.NewScript(`
local clock=redis.call('TIME')
local now=tonumber(clock[1])*1000+math.floor(tonumber(clock[2])/1000)
local cap=tonumber(ARGV[1])
local values=redis.call('HMGET',KEYS[1],'t','at')
local tokens=tonumber(values[1]) or cap
local last=tonumber(values[2]) or now
tokens=math.min(cap,tokens+math.max(0,now-last)*cap/60000)
local wait=0
if tokens>=1 then tokens=tokens-1 else wait=math.ceil((1-tokens)*60/cap) end
redis.call('HSET',KEYS[1],'t',tokens,'at',math.max(now,last))
redis.call('PEXPIRE',KEYS[1],120000)
return wait`)

type bucket struct {
	at     time.Time
	tokens float64
}
type Limiter struct {
	Redis *redis.Client
	mu    sync.Mutex
	local map[string]bucket
}

func (l *Limiter) Allow(ctx context.Context, route, subject string, perMinute int, public bool) (int, error) {
	key := fmt.Sprintf("kf:rate:%s:%x", route, sha256.Sum256([]byte(subject)))
	wait, err := take.Run(ctx, l.Redis, []string{key}, perMinute).Int()
	if err == nil || !public {
		return wait, err
	}
	return l.fallback(key, time.Now()), nil
}

func (l *Limiter) fallback(key string, now time.Time) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.local == nil {
		l.local = make(map[string]bucket)
	}
	b, ok := l.local[key]
	if !ok {
		if len(l.local) >= 4096 {
			for id, old := range l.local {
				if now.Sub(old.at) > time.Minute {
					delete(l.local, id)
				}
			}
			if len(l.local) >= 4096 {
				return 1
			}
		}
		b = bucket{now, 30}
	}
	b.tokens = math.Min(30, b.tokens+now.Sub(b.at).Seconds()/2)
	b.at = now
	wait := 0
	if b.tokens >= 1 {
		b.tokens--
	} else {
		wait = int(math.Ceil((1 - b.tokens) * 2))
	}
	l.local[key] = b
	return wait
}
