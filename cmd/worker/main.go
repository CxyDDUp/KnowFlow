package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
	"github.com/CxyDDUp/KnowFlow/internal/reaction"
)

func main() {
	if err := run(); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("worker stopped", "reason", "check database, schema and Kafka")
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := database.Open(ctx, os.Getenv("KNOWFLOW_MYSQL_DSN"))
	if err != nil {
		return err
	}
	defer db.SQL.Close()
	if err = database.Verify(ctx, db.SQL); err != nil {
		return err
	}
	client, err := reaction.Connect(os.Getenv("KNOWFLOW_KAFKA_BROKERS"), true)
	if err != nil {
		return err
	}
	defer client.Close()
	return client.Run(ctx, reaction.Store{DB: db.SQL})
}
