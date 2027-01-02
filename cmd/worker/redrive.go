package main

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/CxyDDUp/KnowFlow/internal/platform/outbox"
	"github.com/CxyDDUp/KnowFlow/internal/reaction"
)

// Only reprocess a stored record. The original operation and event tables
// remain authoritative even if the queue contained an invalid message.
func redrive(ctx context.Context, c outbox.Consumer, group, operator string, partition, offset int64) error {
	if operator == "" || partition < 0 || offset < 0 {
		return errors.New("missing redrive coordinates")
	}
	var raw []byte
	err := c.DB.QueryRowContext(ctx, "SELECT raw_message FROM dead_letters WHERE consumer=? AND shard=? AND position_id=? AND resolved_at IS NULL", group, partition, offset).Scan(&raw)
	if err != nil {
		return err
	}
	switch group {
	case "notifications", "counts", "feed", "search", "knowledge":
		err = c.Apply(ctx, raw)
	case "reactions":
		var command reaction.Command
		if err = json.Unmarshal(raw, &command); err != nil {
			return err
		}
		err = (reaction.Store{DB: c.DB}).Process(ctx, []reaction.Command{command})
	default:
		return errors.New("unknown consumer")
	}
	if err != nil {
		return err
	}
	_, err = c.DB.ExecContext(ctx, `UPDATE dead_letters SET resolved_at=UTC_TIMESTAMP(6),resolved_by=?
 WHERE consumer=? AND shard=? AND position_id=? AND resolved_at IS NULL`, operator, group, partition, offset)
	return err
}
