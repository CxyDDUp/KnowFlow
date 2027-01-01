// Package snowflake reserves logical millisecond slots per node in MySQL.
// Two processes configured with the same node never own the same slot.
// Unused sequences are discarded on restart.
package snowflake

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"sync"
	"time"
)

const epoch int64 = 1704067200000 // 2024-01-01 UTC

type Generator struct {
	mu            sync.Mutex
	node, ms, seq int64
	now           func() int64
	reserve       func(context.Context, int64) (int64, error)
}

func New(db *sql.DB, node int64) (*Generator, error) {
	if node < 0 || node > 1023 {
		return nil, errors.New("node must be between 0 and 1023")
	}
	return &Generator{node: node, now: func() int64 { return time.Now().UnixMilli() - epoch },
		reserve: func(ctx context.Context, ms int64) (int64, error) {
			result, err := db.ExecContext(ctx, `INSERT INTO id_slots(node_id,last_ms) VALUES(?,LAST_INSERT_ID(?))
 ON DUPLICATE KEY UPDATE last_ms=LAST_INSERT_ID(GREATEST(last_ms+1,?))`, node, ms, ms)
			if err != nil {
				return 0, err
			}
			return result.LastInsertId()
		}}, nil
}

// Next must be called before opening a transaction to avoid nested pool waits.
func (g *Generator) Next(ctx context.Context) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	now := g.now()
	if now > g.ms || g.ms == 0 || g.seq == 4096 {
		ms, err := g.reserve(ctx, max(now, g.ms+1))
		if err != nil {
			return "", err
		}
		if ms <= g.ms || ms >= 1<<41 {
			return "", errors.New("invalid clock reservation")
		}
		g.ms, g.seq = ms, 0
	}
	id := g.ms<<22 | g.node<<12 | g.seq
	g.seq++
	return strconv.FormatInt(id, 10), nil
}
