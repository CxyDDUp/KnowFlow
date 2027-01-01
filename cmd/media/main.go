package main

import (
	"context"
	"fmt"
	"github.com/CxyDDUp/KnowFlow/internal/media"
	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
	"os"
	"time"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "media operation failed, check command and storage configuration")
		os.Exit(1)
	}
}
func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	objects, err := media.Open()
	if err != nil {
		return err
	}
	if len(os.Args) == 2 && os.Args[1] == "init" {
		return media.InitBucket(ctx, objects)
	}
	if len(os.Args) != 2 || os.Args[1] != "cleanup" {
		return media.Invalid
	}
	pool, err := database.Open(ctx, os.Getenv("KNOWFLOW_MYSQL_DSN"))
	if err != nil {
		return err
	}
	defer pool.SQL.Close()
	store := media.Store{DB: pool.SQL, Objects: objects}
	n, err := store.Cleanup(ctx)
	fmt.Println("removed", n)
	return err
}
