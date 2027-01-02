package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"github.com/CxyDDUp/KnowFlow/internal/counter"
	"github.com/CxyDDUp/KnowFlow/internal/distribution"
	"github.com/CxyDDUp/KnowFlow/internal/knowledge"
	"github.com/CxyDDUp/KnowFlow/internal/platform/observe"
	"github.com/CxyDDUp/KnowFlow/internal/platform/outbox"
	"github.com/CxyDDUp/KnowFlow/internal/search"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
	"github.com/CxyDDUp/KnowFlow/internal/reaction"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("worker stopped", "reason", "check database, schema and Kafka")
		os.Exit(1)
	}
}

func run() error {
	role := flag.String("role", "reactions", "reactions, notifications, inspect, replay, redrive")
	from := flag.Int64("from", 1, "first event ID")
	to := flag.Int64("to", 1<<63-1, "last event ID")
	operator := flag.String("operator", "", "operator name")
	partition := flag.Int64("partition", -1, "dead letter partition")
	offset := flag.Int64("offset", -1, "dead letter offset")
	group := flag.String("consumer", "notifications", "dead letter consumer")
	flag.Parse()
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
	closeObserver, err := observe.Open(ctx, db.SQL, *role)
	if err != nil {
		return err
	}
	defer closeObserver()
	consumer := outbox.Consumer{DB: db.SQL, Group: "notifications", Handle: outbox.Notify}
	if *role == "counts" || *group == "counts" {
		cache, err := counter.Open(os.Getenv("KNOWFLOW_REDIS_URL"), os.Getenv("KNOWFLOW_COUNTER_ENCODING"))
		if err != nil {
			return err
		}
		defer cache.R.Close()
		consumer.Group = "counts"
		consumer.Handle = counter.Store{DB: db.SQL, Cache: cache}.Project
	}
	if *role == "feed" || *group == "feed" {
		config, err := distribution.Load()
		if err != nil {
			return err
		}
		consumer.Group = "feed"
		consumer.Handle = config.Project
	}
	if *role == "search" || *group == "search" {
		consumer.Group = "search"
		consumer.Handle = search.Open(db.SQL, nil).Project
	}
	if *role == "knowledge" || *group == "knowledge" {
		consumer.Group = "knowledge"
		consumer.Handle = knowledge.Open(db.SQL).Project
	}
	switch *role {
	case "redrive":
		return redrive(ctx, consumer, *group, *operator, *partition, *offset)
	case "notifications", "counts", "feed", "search", "knowledge":
		return consumer.Run(ctx, os.Getenv("KNOWFLOW_KAFKA_BROKERS"))
	case "inspect":
		var pending, dead int64
		err := db.SQL.QueryRowContext(ctx, `SELECT COUNT(*),(SELECT COUNT(*) FROM dead_letters WHERE resolved_at IS NULL)
 FROM outbox o LEFT JOIN event_receipts r ON o.id=r.event_id AND r.consumer=?
 WHERE o.id BETWEEN ? AND ? AND r.event_id IS NULL`, consumer.Group, *from, *to).Scan(&pending, &dead)
		if err == nil {
			fmt.Println("pending", pending, "dead", dead)
		}
		return err
	case "replay":
		if *to == 1<<63-1 {
			return errors.New("specify end of range")
		}
		return consumer.Replay(ctx, *from, *to, *operator)
	case "reactions":
	default:
		return errors.New("unknown worker role")
	}
	client, err := reaction.Connect(os.Getenv("KNOWFLOW_KAFKA_BROKERS"), true)
	if err != nil {
		return err
	}
	defer client.Close()
	return client.Run(ctx, reaction.Store{DB: db.SQL})
}
