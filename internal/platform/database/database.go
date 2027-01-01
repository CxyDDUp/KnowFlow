// Package database owns the process-wide MySQL pool. A failed connection never
// changes the chosen storage mode.
package database

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"time"

	mysql "github.com/go-sql-driver/mysql"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Pool struct {
	SQL *sql.DB
	ORM *gorm.DB
}

func Open(ctx context.Context, raw string) (*Pool, error) {
	cfg, err := mysql.ParseDSN(raw)
	if err != nil || cfg.DBName == "" || cfg.User == "" || cfg.MultiStatements || cfg.AllowAllFiles {
		return nil, errors.New("invalid KNOWFLOW_MYSQL_DSN: specify credentials and database")
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.Timeout = time.Second
	cfg.ReadTimeout = 5 * time.Second
	cfg.WriteTimeout = 5 * time.Second
	conn, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, errors.New("invalid MySQL connection options")
	}
	db := sql.OpenDB(conn)
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(3 * time.Minute)
	db.SetConnMaxIdleTime(time.Minute)
	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err = retry(startup, db.PingContext); err != nil {
		db.Close()
		return nil, err
	}
	orm, err := gorm.Open(gormmysql.New(gormmysql.Config{Conn: db, SkipInitializeWithVersion: true}), &gorm.Config{DisableAutomaticPing: true, Logger: logger.Discard})
	if err != nil {
		db.Close()
		return nil, errors.New("MySQL initialization failed")
	}
	return &Pool{SQL: db, ORM: orm}, nil
}

func retry(ctx context.Context, ping func(context.Context) error) error {
	for i := 0; i < 5; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond << (i - 1)):
			}
		}
		attempt, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
		err := ping(attempt)
		cancel()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !Unavailable(err) {
			return errors.New("MySQL rejected connection; check database, credentials and permissions")
		}
	}
	return errors.New("MySQL unavailable after 5 attempts")
}

func Unavailable(err error) bool {
	var network net.Error
	var server *mysql.MySQLError
	if errors.As(err, &server) {
		switch server.Number {
		case 1040, 1053, 1158, 1159, 1160, 1161, 1205, 1213, 2006, 2013:
			return true
		}
	}
	return errors.As(err, &network) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, mysql.ErrInvalidConn) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, sql.ErrConnDone)
}
