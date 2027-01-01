package counter

import (
	"errors"
	"math"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestCodecAndShard(t *testing.T) {
	want := Value{1, 2, math.MaxUint32, math.MaxUint64}
	b := want.Encode()
	got, err := Decode(b)
	if len(b) != 20 || err != nil || got != want {
		t.Fatal(got, err)
	}
	for _, n := range []uint64{0, 8191, 8192, 8193, 1 << 60, math.MaxUint64} {
		s, b := position(n)
		if b >= shardSize || s*shardSize+uint64(b) != n {
			t.Fatal(s, b)
		}
	}
}

func TestRedis(t *testing.T) {
	url := os.Getenv("KF_TEST_REDIS")
	if url == "" {
		t.Skip("requires isolated Redis from scripts/mysql_test.py")
	}
	ctx := t.Context()
	cache, err := Open(url, "compact")
	if err != nil {
		t.Fatal(err)
	}
	defer cache.R.Close()
	key := "test-limits"
	for i := range 4 {
		for _, tc := range []struct {
			value Value
			delta int
		}{{Value{}, -1}, {Value{math.MaxUint32, math.MaxUint32, math.MaxUint32, math.MaxUint64}, 1}} {
			if err = cache.write(ctx, key, tc.value, "", 0, false); err != nil {
				t.Fatal(err)
			}
			if err = cache.Step(ctx, key, i, tc.delta); !errors.Is(err, ErrOverflow) {
				t.Fatal(i, err)
			}
			got, err := cache.Read(ctx, key)
			if err != nil || got != tc.value {
				t.Fatal(got, err)
			}
		}
	}
	v := Value{10, 20, 30, math.MaxUint32}
	for _, n := range []uint64{8191, 8192, 1 << 60} {
		if err = cache.write(ctx, key, v, "like", n, true); err != nil {
			t.Fatal(err)
		}
		k, bit := bitmap(key, "like", n)
		if cache.R.GetBit(ctx, k, bit).Val() != 1 {
			t.Fatal(n)
		}
	}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			for range 20 {
				if err := cache.Step(ctx, key, 3, 1); err != nil {
					t.Error(err)
				}
				if err := cache.Step(ctx, key, 0, 1); err != nil {
					t.Error(err)
				}
				if err := cache.Step(ctx, key, 0, -1); err != nil {
					t.Error(err)
				}
			}
			_ = i
		})
	}
	wg.Wait()
	got, err := cache.Read(ctx, key)
	v.Views += 400
	if err != nil || got != v {
		t.Fatal(got, v, err)
	}
	// A missing temporary key must leave every original untouched.
	original := cache.key(key)
	staged := original + ":stage:test"
	if err := cache.R.Set(ctx, staged, "bad", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	nswapped, err := cutover.Run(ctx, cache.R, []string{original, staged, original + ":other", original + ":absent"}).Int()
	if err != nil || nswapped != 0 {
		t.Fatal(nswapped, err)
	}
	if after, err := cache.Read(ctx, key); err != nil || after != v {
		t.Fatal(after, err)
	}
	const n = 1000
	for _, hash := range []bool{true, false} {
		cache.Hash = hash
		start := time.Now()
		for i := range n {
			if err = cache.write(ctx, "bench"+strconv.Itoa(i), v, "", 0, false); err != nil {
				t.Fatal(err)
			}
		}
		write := time.Since(start)
		start = time.Now()
		for i := range n {
			got, err := cache.Read(ctx, "bench"+strconv.Itoa(i))
			if err != nil || got != v {
				t.Fatal(got, err)
			}
		}
		read := time.Since(start)
		var usage int64
		for i := range n {
			u, err := cache.R.MemoryUsage(ctx, cache.key("bench"+strconv.Itoa(i))).Result()
			if err != nil {
				t.Fatal(err)
			}
			usage += u
		}
		t.Logf("hash=%t records=%d bytes=%d write_ops_s=%.1f read_ops_s=%.1f write_us=%.1f read_us=%.1f", hash, n, usage, n/write.Seconds(), n/read.Seconds(), float64(write.Microseconds())/n, float64(read.Microseconds())/n)
	}
}
