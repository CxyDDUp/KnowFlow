package outbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/CxyDDUp/KnowFlow/internal/platform/observe"
	"go.opentelemetry.io/otel/attribute"
	"log/slog"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

const Topic = "knowflow.events"

type Handler func(context.Context, *sql.Tx, []byte) error

type Consumer struct {
	DB     *sql.DB
	Group  string
	Handle Handler
}

func (c Consumer) Apply(ctx context.Context, raw []byte) error {
	var e Event
	if json.Unmarshal(raw, &e) != nil || e.Key == "" || e.ID == "" || e.Version < 1 || e.Type == "" {
		return errors.New("invalid event")
	}
	tx, err := c.DB.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Only project records attested by this database, using the canonical
	// payload. Kafka redelivery and operator replay share the same receipt.
	var data []byte
	if err = tx.QueryRowContext(ctx, "SELECT payload FROM outbox WHERE id=? AND aggregateid=? AND version=? AND type=?", e.ID, e.Key, e.Version, e.Type).Scan(&data); err != nil {
		return err
	}
	var canonical Event
	if err = json.Unmarshal(data, &canonical); err != nil {
		return err
	}
	ctx, span := observe.Start(observe.Parent(ctx, canonical.Trace), "worker."+c.Group)
	defer span.End()
	span.SetAttributes(attribute.String("event.id", canonical.ID))
	started := time.Now()
	res, err := tx.ExecContext(ctx, "INSERT INTO event_receipts VALUES(?,?,UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE processed_at=processed_at", c.Group, e.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil
	}
	if err = c.Handle(ctx, tx, data); err != nil {
		return err
	}
	err = tx.Commit()
	slog.InfoContext(ctx, "worker.projection", "consumer", c.Group, "event_id", canonical.ID, "request_id", canonical.Trace, "duration_ms", time.Since(started).Milliseconds(), "committed", err == nil)
	return err
}

func Retry(ctx context.Context, do func() error) error {
	var err error
	for i := range 5 {
		if i != 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond << (i - 1)):
			}
		}
		err = do()
		if err == nil {
			return nil
		}
	}
	return err
}

func Dead(ctx context.Context, db *sql.DB, group string, r *kgo.Record) error {
	_, err := db.ExecContext(ctx, `INSERT INTO dead_letters(consumer,topic,shard,position_id,raw_message,created_at)
 VALUES(?,?,?,?,?,UTC_TIMESTAMP(6)) ON DUPLICATE KEY UPDATE position_id=position_id`, group, r.Topic, r.Partition, r.Offset, append([]byte{}, r.Value...))
	if err == nil {
		slog.Error("worker.dead_letter", "consumer", group, "topic", r.Topic, "partition", r.Partition, "offset", r.Offset)
	}
	return err
}

func (c Consumer) Run(ctx context.Context, brokers string) error {
	if brokers == "" {
		return errors.New("missing broker")
	}
	client, err := kgo.NewClient(kgo.SeedBrokers(strings.Split(brokers, ",")...), kgo.ConsumerGroup("knowflow-"+c.Group+"-v1"), kgo.ConsumeTopics(Topic), kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll())
	if err != nil {
		return err
	}
	defer client.Close()
	defer client.AllowRebalance()
	for ctx.Err() == nil {
		fetch := client.PollRecords(ctx, 25)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, failure := range fetch.Errors() {
			slog.Warn("worker.fetch_retry", "partition", failure.Partition)
		}
		records := fetch.Records()
		for _, r := range records {
			err = Retry(ctx, func() error { return c.Apply(ctx, r.Value) })
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err = Dead(ctx, c.DB, c.Group, r); err != nil {
					return err
				}
			}
		}
		if len(records) > 0 {
			if err = client.CommitRecords(ctx, records...); err != nil {
				return err
			}
		}
		client.AllowRebalance()
	}
	return ctx.Err()
}

// Replay iterates only missing receipts in a bounded range. The projector
// cannot send external messages. Any interrupted run retains an open audit row.
func (c Consumer) Replay(ctx context.Context, from, to int64, operator string) error {
	if from <= 0 || to < from || operator == "" {
		return errors.New("replay requires range and operator")
	}
	result, err := c.DB.ExecContext(ctx, "INSERT INTO replay_log(operator_name,consumer,first_id,last_id,started_at) VALUES(?,?,?,?,UTC_TIMESTAMP(6))", operator, c.Group, from, to)
	if err != nil {
		return err
	}
	run, err := result.LastInsertId()
	if err != nil {
		return err
	}
	rows, err := c.DB.QueryContext(ctx, `SELECT o.payload FROM outbox o LEFT JOIN event_receipts r ON r.event_id=o.id AND r.consumer=?
 WHERE o.id BETWEEN ? AND ? AND r.event_id IS NULL ORDER BY o.id`, c.Group, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var data []byte
		if err = rows.Scan(&data); err != nil {
			return err
		}
		if err = c.Apply(ctx, data); err != nil {
			return err
		}
		n++
	}
	if err = rows.Err(); err != nil {
		return err
	}
	_, err = c.DB.ExecContext(ctx, "UPDATE replay_log SET finished_at=UTC_TIMESTAMP(6),applied=? WHERE id=?", n, run)
	return err
}
