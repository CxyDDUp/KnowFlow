package reaction

import (
	"context"
	"database/sql"
	"errors"
	"github.com/CxyDDUp/KnowFlow/internal/platform/observe"
	"regexp"
	"sort"

	"github.com/CxyDDUp/KnowFlow/internal/platform/outbox"
	"github.com/CxyDDUp/KnowFlow/internal/platform/requestid"
	"github.com/go-sql-driver/mysql"
)

var (
	ErrInvalid  = errors.New("invalid reaction")
	ErrConflict = errors.New("operation conflict")
	ErrQueue    = errors.New("queue unavailable")
	opID        = regexp.MustCompile("^[a-zA-Z0-9_-]{1,80}$")
)

type Publisher interface {
	Send(context.Context, Command) error
}
type Store struct {
	DB  *sql.DB
	IDs interface {
		Next(context.Context) (string, error)
	}
	Queue Publisher
	Sync  bool
}

type Command struct {
	User      string `json:"user_id"`
	Article   string `json:"article_id"`
	Kind      string `json:"kind"`
	Operation string `json:"operation_id"`
	Version   uint64 `json:"version"`
	Active    bool   `json:"active"`
}

func (c Command) key() string { return c.User + ":" + c.Article + ":" + c.Kind }

type Result struct {
	Command
	Status string `json:"status"`
}

func (s Store) Status(ctx context.Context, user, op string) (Result, error) {
	var r Result
	err := s.DB.QueryRowContext(ctx, "SELECT user_id,article_id,kind,operation_id,version,active,status FROM reaction_ops WHERE user_id=? AND operation_id=?", user, op).Scan(&r.User, &r.Article, &r.Kind, &r.Operation, &r.Version, &r.Active, &r.Status)
	return r, err
}

func (s Store) Submit(ctx context.Context, c Command) (Result, error) {
	if !opID.MatchString(c.Operation) || (c.Kind != "like" && c.Kind != "favorite") {
		return Result{}, ErrInvalid
	}
	r, err := s.Status(ctx, c.User, c.Operation)
	if errors.Is(err, sql.ErrNoRows) {
		r, err = s.reserve(ctx, c)
		var e *mysql.MySQLError
		if errors.As(err, &e) && e.Number == 1062 {
			r, err = s.Status(ctx, c.User, c.Operation)
		}
	}
	if err != nil {
		return Result{}, err
	}
	if r.key() != c.key() || r.Active != c.Active {
		return Result{}, ErrConflict
	}
	if r.Status != "unconfirmed" {
		return r, nil
	}
	if s.Sync {
		if err = s.Process(ctx, []Command{r.Command}); err != nil {
			return Result{}, err
		}
	} else {
		if s.Queue == nil || s.Queue.Send(ctx, r.Command) != nil {
			return Result{}, ErrQueue
		}
		_, err = s.DB.ExecContext(ctx, "UPDATE reaction_ops SET status='queued' WHERE user_id=? AND operation_id=? AND status='unconfirmed'", c.User, c.Operation)
		if err != nil {
			return Result{}, err
		}
	}
	return s.Status(ctx, c.User, c.Operation)
}

func (s Store) reserve(ctx context.Context, c Command) (Result, error) {
	event, err := s.IDs.Next(ctx)
	if err != nil {
		return Result{}, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback()
	var state string
	err = tx.QueryRowContext(ctx, "SELECT state FROM articles WHERE id=? FOR SHARE", c.Article).Scan(&state)
	if err != nil {
		return Result{}, err
	}
	if state != "published" {
		if c.Kind != "favorite" || c.Active {
			return Result{}, sql.ErrNoRows
		}
		var exists int
		if err = tx.QueryRowContext(ctx, "SELECT 1 FROM reactions WHERE user_id=? AND article_id=? AND kind='favorite' AND active", c.User, c.Article).Scan(&exists); err != nil {
			return Result{}, err
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO reactions(user_id,article_id,kind,issued) VALUES(?,?,?,1)
 ON DUPLICATE KEY UPDATE issued=issued+1`, c.User, c.Article, c.Kind)
	if err != nil {
		return Result{}, err
	}
	err = tx.QueryRowContext(ctx, "SELECT issued FROM reactions WHERE user_id=? AND article_id=? AND kind=?", c.User, c.Article, c.Kind).Scan(&c.Version)
	if err != nil {
		return Result{}, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO reaction_ops(user_id,operation_id,article_id,kind,version,active,event_id,trace_id,status,created_at)
 VALUES(?,?,?,?,?,?,?,?,'unconfirmed',UTC_TIMESTAMP(6))`, c.User, c.Operation, c.Article, c.Kind, c.Version, c.Active, event, requestid.From(ctx))
	if err != nil {
		return Result{}, err
	}
	return Result{c, "unconfirmed"}, tx.Commit()
}

// Process coalesces a batch by relationship. One transaction per relationship
// writes at most one state transition and retains every operation receipt.
func (s Store) Process(ctx context.Context, batch []Command) error {
	groups := map[string][]Command{}
	for _, c := range batch {
		groups[c.key()] = append(groups[c.key()], c)
	}
	for _, group := range groups {
		sort.Slice(group, func(i, j int) bool { return group[i].Version > group[j].Version })
		if err := s.apply(ctx, group); err != nil {
			return err
		}
	}
	return nil
}

func (s Store) apply(ctx context.Context, group []Command) error {
	first := group[0]
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var author, visibility string
	if err = tx.QueryRowContext(ctx, "SELECT author_id,state FROM articles WHERE id=? FOR SHARE", first.Article).Scan(&author, &visibility); err != nil {
		return err
	}
	var current State
	err = tx.QueryRowContext(ctx, "SELECT version,active FROM reactions WHERE user_id=? AND article_id=? AND kind=? FOR UPDATE", first.User, first.Article, first.Kind).Scan(&current.Version, &current.Liked)
	if err != nil {
		return err
	}
	for _, c := range group {
		var saved Command
		var event, status, trace string
		err = tx.QueryRowContext(ctx, `SELECT user_id,article_id,kind,operation_id,version,active,event_id,status,trace_id
 FROM reaction_ops WHERE user_id=? AND operation_id=? FOR UPDATE`, c.User, c.Operation).Scan(&saved.User, &saved.Article, &saved.Kind, &saved.Operation, &saved.Version, &saved.Active, &event, &status, &trace)
		if err != nil {
			return err
		}
		if saved != c {
			return ErrConflict
		}
		if status != "queued" && status != "unconfirmed" {
			continue
		}
		next, delta, err := Apply(current, State{c.Version, c.Active})
		if err != nil {
			return ErrConflict
		}
		switch {
		case c.Version <= current.Version:
			status = "superseded"
		case visibility != "published" && (c.Kind != "favorite" || c.Active):
			status = "failed"
		default:
			status = "applied"
			current = next
			_, err = tx.ExecContext(ctx, "UPDATE reactions SET version=?,active=?,updated_at=UTC_TIMESTAMP(6) WHERE user_id=? AND article_id=? AND kind=?", c.Version, c.Active, c.User, c.Article, c.Kind)
			if err != nil {
				return err
			}
			if delta != 0 {
				project, span := observe.Start(observe.Parent(ctx, trace), "worker.reactions")
				err = outbox.Append(requestid.With(project, trace), tx, outbox.Event{ID: event, Aggregate: "reaction", Key: c.key(), Version: int64(c.Version), Type: "reaction." + c.Kind, Data: map[string]any{"user_id": c.User, "article_id": c.Article, "author_id": author, "active": c.Active, "delta": delta}})
				span.End()
				if err != nil {
					return err
				}
			}
		}
		_, err = tx.ExecContext(ctx, "UPDATE reaction_ops SET status=? WHERE user_id=? AND operation_id=?", status, c.User, c.Operation)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
