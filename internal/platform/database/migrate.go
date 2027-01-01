package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
)

//go:embed migrations/*.sql
var migrations embed.FS

var ErrSchema = errors.New("incompatible or incomplete schema: check migration history and run cmd/migrate")

type reader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func history(ctx context.Context, db reader, files []string) (int, error) {
	rows, err := db.QueryContext(ctx, "SELECT name, digest, dirty FROM schema_migrations ORDER BY name")
	if err != nil {
		return 0, ErrSchema
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		var name, digest string
		var dirty bool
		if err = rows.Scan(&name, &digest, &dirty); err != nil || dirty || count >= len(files) || files[count] != name {
			return 0, ErrSchema
		}
		b, err := migrations.ReadFile(name)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != digest {
			return 0, ErrSchema
		}
		count++
	}
	return count, rows.Err()
}

func Verify(ctx context.Context, db *sql.DB) error {
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	count, err := history(ctx, db, files)
	if err != nil || count != len(files) {
		return ErrSchema
	}
	return Ready(ctx, db)
}

func Ready(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "SELECT id, username, password_hash, nickname, avatar, bio, created_at, updated_at FROM users LIMIT 0")
	if err != nil {
		return err
	}
	return rows.Close()
}

// Apply serializes migrations on one connection. MySQL DDL commits implicitly,
// so a failed or interrupted migration stays dirty until explicitly repaired.
func Apply(ctx context.Context, db *sql.DB) error {
	c, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	var locked int
	if err = c.QueryRowContext(ctx, "SELECT GET_LOCK(CONCAT('kf:', SHA1(DATABASE())), 5)").Scan(&locked); err != nil || locked != 1 {
		return errors.New("migration lock unavailable")
	}
	defer c.ExecContext(context.Background(), "SELECT RELEASE_LOCK(CONCAT('kf:', SHA1(DATABASE())))")
	if _, err = c.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS schema_migrations(name VARCHAR(190) PRIMARY KEY, digest CHAR(64) NOT NULL, dirty BOOLEAN NOT NULL)"); err != nil {
		return err
	}
	files, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	n, err := history(ctx, c, files)
	if err != nil {
		return err
	}
	for _, name := range files[n:] {
		b, err := migrations.ReadFile(name)
		if err != nil {
			return err
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(b))
		if _, err = c.ExecContext(ctx, "INSERT INTO schema_migrations (name,digest,dirty) VALUES (?,?,TRUE)", name, digest); err != nil {
			return err
		}
		if _, err = c.ExecContext(ctx, string(b)); err != nil {
			return fmt.Errorf("failed migration %s: %w", name, err)
		}
		if _, err = c.ExecContext(ctx, "UPDATE schema_migrations SET dirty=FALSE WHERE name=?", name); err != nil {
			return err
		}
	}
	return nil
}
