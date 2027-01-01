package outbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/CxyDDUp/KnowFlow/internal/distribution"
	"github.com/CxyDDUp/KnowFlow/internal/platform/requestid"
	"os"
	"time"
)

type Event struct {
	ID        string    `json:"id"`
	Aggregate string    `json:"aggregate"`
	Key       string    `json:"key"`
	Type      string    `json:"type"`
	Version   int64     `json:"version"`
	Trace     string    `json:"trace_id"`
	Time      time.Time `json:"created_at"`
	Data      any       `json:"data"`
}

func Append(ctx context.Context, tx *sql.Tx, e Event) error {
	e.Trace = requestid.From(ctx)
	e.Time = time.Now().UTC().Truncate(time.Microsecond)
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO outbox(id,aggregatetype,aggregateid,type,version,payload,trace_id,created_at) VALUES(?,?,?,?,?,?,?,?)", e.ID, e.Aggregate, e.Key, e.Type, e.Version, data, e.Trace, e.Time)
	if err != nil {
		return err
	}
	if os.Getenv("KNOWFLOW_EVENT_MODE") == "inline" {
		if err = Notify(ctx, tx, data); err != nil {
			return err
		}
		config, err := distribution.Load()
		if err != nil {
			return err
		}
		return config.Project(ctx, tx, data)
	}
	return nil
}
