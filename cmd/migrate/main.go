package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
)

func main() {
	if err := migrate(); err != nil {
		fmt.Fprintln(os.Stderr, "migration failed:", err)
		os.Exit(1)
	}
	fmt.Println("MySQL schema up to date")
}
func migrate() error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := database.Open(ctx, os.Getenv("KNOWFLOW_MYSQL_DSN"))
	if err != nil {
		return err
	}
	defer pool.SQL.Close()
	if err = database.Apply(ctx, pool.SQL); err != nil {
		return err
	}
	return database.Verify(ctx, pool.SQL)
}
