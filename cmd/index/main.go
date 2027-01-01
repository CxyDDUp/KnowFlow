package main

import (
	"context"
	"fmt"
	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
	"github.com/CxyDDUp/KnowFlow/internal/search"
	"os"
	"time"
)

func main() {
	if run() != nil {
		fmt.Fprintln(os.Stderr, "index failed, verify schema and Elasticsearch settings")
		os.Exit(1)
	}
}
func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
	defer cancel()
	pool, err := database.Open(ctx, os.Getenv("KNOWFLOW_MYSQL_DSN"))
	if err != nil {
		return err
	}
	defer pool.SQL.Close()
	if err = database.Verify(ctx, pool.SQL); err != nil {
		return err
	}
	return search.Open(pool.SQL, nil).Rebuild(ctx)
}
