package counter

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
)

type Cache struct {
	R    *redis.Client
	Hash bool
}

func Open(endpoint, encoding string) (Cache, error) {
	if encoding != "" && encoding != "compact" && encoding != "hash" {
		return Cache{}, errors.New("unknown counter encoding")
	}
	options, err := redis.ParseURL(endpoint)
	if err != nil {
		return Cache{}, errors.New("invalid counter Redis URL")
	}
	options.DialTimeout = 300 * time.Millisecond
	options.ReadTimeout = 500 * time.Millisecond
	options.WriteTimeout = 500 * time.Millisecond
	options.MaxRetries = -1
	options.DialerRetries = 1
	options.ContextTimeoutEnabled = true
	return Cache{redis.NewClient(options), encoding == "hash"}, nil
}

func (c Cache) key(article string) string {
	suffix := "compact"
	if c.Hash {
		suffix = "hash"
	}
	return "kf:{" + article + "}:counts:" + suffix
}
func bitmap(article, kind string, ordinal uint64) (string, int64) {
	shard, bit := position(ordinal)
	return fmt.Sprintf("kf:{%s}:bits:%s:%d", article, kind, shard), bit
}
func (c Cache) Read(ctx context.Context, article string) (Value, error) {
	key := c.key(article)
	if !c.Hash {
		raw, err := c.R.Get(ctx, key).Bytes()
		if err != nil {
			return Value{}, err
		}
		return Decode(raw)
	}
	fields, err := c.R.HMGet(ctx, key, "likes", "favorites", "comments", "views").Result()
	if err != nil {
		return Value{}, err
	}
	var nums [4]uint64
	for i, f := range fields {
		if f == nil {
			return Value{}, redis.Nil
		}
		bits := 32
		if i == 3 {
			bits = 64
		}
		nums[i], err = strconv.ParseUint(fmt.Sprint(f), 10, bits)
		if err != nil {
			return Value{}, err
		}
	}
	return Value{uint32(nums[0]), uint32(nums[1]), uint32(nums[2]), nums[3]}, nil
}

// Update the counter and one bitmap position inside the same Redis slot.
var put = redis.NewScript(`
if ARGV[1]=='hash' then
 redis.call('HSET',KEYS[1],'likes',ARGV[2],'favorites',ARGV[3],'comments',ARGV[4],'views',ARGV[5])
else
 redis.call('SET',KEYS[1],ARGV[6])
end
if #KEYS==2 then redis.call('SETBIT',KEYS[2],ARGV[7],ARGV[8]) end
return 1`)

func (c Cache) write(ctx context.Context, article string, v Value, kind string, ordinal uint64, active bool) error {
	keys := []string{c.key(article)}
	var bit int64
	if kind != "" {
		key, b := bitmap(article, kind, ordinal)
		keys = append(keys, key)
		bit = b
	}
	mode := "compact"
	if c.Hash {
		mode = "hash"
	}
	return put.Run(ctx, c.R, keys, mode, v.Likes, v.Favorites, v.Comments, v.Views, v.Encode(), bit, active).Err()
}

// Redis BITFIELD cannot address an unsigned 64-bit field. Split views into
// two 32-bit words and check carry/borrow before mutating either word.
var increment = redis.NewScript(`
if redis.call('STRLEN',KEYS[1])~=20 then return -2 end
local off,delta=tonumber(ARGV[1]),tonumber(ARGV[2])
if off<96 then
 local r=redis.call('BITFIELD',KEYS[1],'OVERFLOW','FAIL','INCRBY','u32',off,delta)
 if not r[1] then return -1 end
else
 local v=redis.call('BITFIELD',KEYS[1],'GET','u32',96,'GET','u32',128)
 local hi,lo=v[1],v[2]+delta
 if lo>4294967295 then hi=hi+1 lo=0 end
 if lo<0 then hi=hi-1 lo=4294967295 end
 if hi<0 or hi>4294967295 then return -1 end
 redis.call('BITFIELD',KEYS[1],'SET','u32',96,hi,'SET','u32',128,lo)
end
return 1`)

func (c Cache) Step(ctx context.Context, article string, index, delta int) error {
	if c.Hash || index < 0 || index > 3 || (delta != 1 && delta != -1) {
		return errors.New("invalid counter step")
	}
	n, err := increment.Run(ctx, c.R, []string{c.key(article)}, index*32, delta).Int()
	if err != nil {
		return err
	}
	if n == -2 {
		return redis.Nil
	}
	if n < 0 {
		slog.Error("counter.rebuild_required", "article_id", article, "field", index)
		return ErrOverflow
	}
	return nil
}
