package counter

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

type Scope struct {
	Article  int64
	Shard    int64
	Sample   int
	Repair   bool
	Operator string
}
type Report struct {
	Run         int64
	Checked     int
	Differences int
}

// Reconcile works in bounded pages. Each article gets an independent cutover,
// so unrelated articles keep accepting writes throughout the run.
func (s Store) Reconcile(ctx context.Context, scope Scope) (report Report, err error) {
	if scope.Article < 0 || scope.Shard < -1 || scope.Sample < 0 || scope.Operator == "" || scope.Article == 0 && scope.Shard >= 0 {
		return report, errors.New("invalid scope")
	}
	summary := fmt.Sprintf("article=%d shard=%d sample=%d repair=%t", scope.Article, scope.Shard, scope.Sample, scope.Repair)
	res, err := s.DB.ExecContext(ctx, `INSERT INTO rebuild_runs(operator_name,scope,started_at,watermark,status)
 SELECT ?,?,UTC_TIMESTAMP(6),COALESCE(MAX(id),0),'running' FROM outbox`, scope.Operator, summary)
	if err != nil {
		return report, err
	}
	report.Run, err = res.LastInsertId()
	if err != nil {
		return report, err
	}
	defer func() {
		status := "complete"
		if err != nil {
			status = "failed"
		}
		end, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, finish := s.DB.ExecContext(end, "UPDATE rebuild_runs SET finished_at=UTC_TIMESTAMP(6),status=? WHERE id=?", status, report.Run)
		if err == nil {
			err = finish
		}
	}()
	var cursor int64
	for {
		query := "SELECT id FROM articles WHERE id>? ORDER BY id LIMIT 100"
		args := []any{cursor}
		if scope.Article > 0 {
			query = "SELECT id FROM articles WHERE id=?"
			args = []any{scope.Article}
		} else if scope.Sample > 0 {
			query = "SELECT id FROM articles ORDER BY RAND() LIMIT ?"
			args = []any{scope.Sample}
		}
		rows, err := s.DB.QueryContext(ctx, query, args...)
		if err != nil {
			return report, err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return report, err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return report, err
		}
		if len(ids) == 0 && scope.Article > 0 {
			return report, sql.ErrNoRows
		}
		for _, id := range ids {
			cursor = id
			if _, err = s.DB.ExecContext(ctx, "UPDATE rebuild_runs SET last_article=? WHERE id=?", id, report.Run); err != nil {
				return report, err
			}
			changed, err := s.reconcileOne(ctx, scope, report.Run, fmt.Sprint(id))
			if err != nil {
				return report, err
			}
			report.Checked++
			if changed {
				report.Differences++
			}
			if _, err = s.DB.ExecContext(ctx, "UPDATE rebuild_runs SET checked=?,differences=? WHERE id=?", report.Checked, report.Differences, report.Run); err != nil {
				return report, err
			}
		}
		if len(ids) < 100 || scope.Sample > 0 || scope.Article > 0 {
			return report, nil
		}
	}
}

func (s Store) reconcileOne(ctx context.Context, scope Scope, run int64, id string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var version int64
	// All relationship, comment, visit and projection writers take a shared or
	// exclusive article lock. Re-read after acquiring it to include late commits.
	if err = tx.QueryRowContext(ctx, "SELECT version FROM articles WHERE id=? FOR UPDATE", id).Scan(&version); err != nil {
		return false, err
	}
	want, err := fact(ctx, tx, id)
	if err != nil {
		return false, err
	}
	if scope.Repair {
		_, err = tx.ExecContext(ctx, `INSERT INTO user_ordinals(user_id) SELECT DISTINCT r.user_id FROM reactions r
 LEFT JOIN user_ordinals u ON u.user_id=r.user_id WHERE article_id=? AND u.ordinal IS NULL
 ON DUPLICATE KEY UPDATE ordinal=user_ordinals.ordinal`, id)
		if err != nil {
			return false, err
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT r.kind,o.ordinal FROM reactions r
 LEFT JOIN user_ordinals o ON r.user_id=o.user_id WHERE article_id=? AND active`, id)
	if err != nil {
		return false, err
	}
	bits := map[string][]byte{}
	var drift []string
	for rows.Next() {
		var kind string
		var n sql.NullInt64
		if err = rows.Scan(&kind, &n); err != nil {
			rows.Close()
			return false, err
		}
		if !n.Valid {
			drift = append(drift, "unmapped")
			continue
		}
		shard, _ := position(uint64(n.Int64))
		if scope.Shard >= 0 && uint64(scope.Shard) != shard {
			continue
		}
		key, offset := bitmap(id, kind, uint64(n.Int64))
		if bits[key] == nil {
			bits[key] = make([]byte, shardSize/8)
		}
		bits[key][offset/8] |= 1 << (7 - offset%8)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return false, err
	}
	r := s.Cache.R
	pattern := "kf:{" + id + "}:bits:*"
	if scope.Shard >= 0 {
		pattern += fmt.Sprintf(":%d", scope.Shard)
	}
	it := r.Scan(ctx, 0, pattern, 128).Iterator()
	for it.Next(ctx) {
		if strings.Contains(it.Val(), ":stage:") {
			continue
		}
		if bits[it.Val()] == nil {
			bits[it.Val()] = []byte{}
		}
	}
	if err = it.Err(); err != nil {
		return false, err
	}
	var keys []string
	for k, b := range bits {
		actual, err := r.Get(ctx, k).Bytes()
		if err != nil && !errors.Is(err, redis.Nil) {
			return false, err
		}
		if !bytes.Equal(bytes.TrimRight(actual, "\x00"), bytes.TrimRight(b, "\x00")) {
			drift = append(drift, k)
			keys = append(keys, k)
		}
	}
	got, err := s.Cache.Read(ctx, id)
	if err != nil && ctx.Err() != nil {
		return false, ctx.Err()
	}
	// Never-published drafts have no projection event. An absent key is
	// expected only for a zero-valued draft with no bitmap drift. HMGET
	// also reports redis.Nil for a partial hash, which is still corruption.
	if version == 0 && want == (Value{}) && len(drift) == 0 && errors.Is(err, redis.Nil) {
		exists, checkErr := r.Exists(ctx, s.Cache.key(id)).Result()
		if checkErr != nil || exists == 0 {
			return false, checkErr
		}
	}
	if err == nil && want == got && len(drift) == 0 {
		return false, nil
	}
	expected, _ := json.Marshal(want)
	var observed any
	if err == nil {
		observed, _ = json.Marshal(got)
	}
	sort.Strings(drift)
	mismatch, _ := json.Marshal(drift)
	_, err = tx.ExecContext(ctx, "INSERT INTO counter_diffs VALUES(?,?,?,?,?,?,'detected')", run, id, version, expected, observed, mismatch)
	if err != nil {
		return true, err
	}
	if scope.Repair {
		err = s.swap(ctx, id, want, keys, bits)
		result := "repaired"
		if err != nil {
			result = "not_switched"
		}
		if _, e := tx.ExecContext(ctx, "UPDATE counter_diffs SET result=? WHERE run_id=? AND article_id=?", result, run, id); e != nil {
			return true, e
		}
	}
	if e := tx.Commit(); e != nil {
		return true, e
	}
	return true, err
}

// All keys share the article hash tag. Check every temporary value before
// renaming any key. A staging failure leaves live reads on the old data.
var cutover = redis.NewScript(`
for i=2,#KEYS,2 do
 if redis.call('EXISTS',KEYS[i])==0 then return 0 end
end
for i=2,#KEYS,2 do
 redis.call('PERSIST',KEYS[i])
 redis.call('RENAME',KEYS[i],KEYS[i-1])
end
return 1`)

func (s Store) swap(ctx context.Context, id string, v Value, keys []string, bits map[string][]byte) error {
	r := s.Cache.R
	suffix := ":stage:" + rand.Text()
	main := s.Cache.key(id)
	pairs := []string{main, main + suffix}
	pipe := r.TxPipeline()
	if s.Cache.Hash {
		pipe.HSet(ctx, main+suffix, "likes", v.Likes, "favorites", v.Favorites, "comments", v.Comments, "views", v.Views)
		pipe.Expire(ctx, main+suffix, time.Minute)
	} else {
		pipe.Set(ctx, main+suffix, v.Encode(), time.Minute)
	}
	for _, key := range keys {
		pipe.Set(ctx, key+suffix, bits[key], time.Minute)
		pairs = append(pairs, key, key+suffix)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return err
	}
	if !s.Cache.Hash {
		raw, err := r.Get(ctx, main+suffix).Bytes()
		if err != nil || !bytes.Equal(raw, v.Encode()) {
			return errors.New("staged count mismatch")
		}
	}
	for _, key := range keys {
		raw, err := r.Get(ctx, key+suffix).Bytes()
		if err != nil || !bytes.Equal(raw, bits[key]) {
			return errors.New("staged bitmap mismatch")
		}
	}
	n, err := cutover.Run(ctx, r, pairs).Int()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("staging keys expired")
	}
	return nil
}
