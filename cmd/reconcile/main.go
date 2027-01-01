package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/counter"
	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "reconciliation failed, inspect rebuild_runs")
		os.Exit(1)
	}
}
func run() error {
	var scope counter.Scope
	flag.Int64Var(&scope.Article, "article", 0, "restrict to article ID")
	flag.Int64Var(&scope.Shard, "shard", -1, "restrict bitmap to a single shard of the given article")
	flag.BoolVar(&scope.Repair, "repair", false, "repair differences after staging and checking")
	flag.IntVar(&scope.Sample, "sample", 0, "sample N articles")
	flag.StringVar(&scope.Operator, "operator", "", "operator name")
	interval := flag.Duration("interval", 0, "repeat after each run, for example 15m")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := database.Open(ctx, os.Getenv("KNOWFLOW_MYSQL_DSN"))
	if err != nil {
		return err
	}
	defer db.SQL.Close()
	cache, err := counter.Open(os.Getenv("KNOWFLOW_REDIS_URL"), os.Getenv("KNOWFLOW_COUNTER_ENCODING"))
	if err != nil {
		return err
	}
	defer cache.R.Close()
	for {
		report, err := (counter.Store{DB: db.SQL, Cache: cache}).Reconcile(ctx, scope)
		fmt.Printf("run=%d checked=%d differences=%d\n", report.Run, report.Checked, report.Differences)
		if err != nil || *interval <= 0 {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(*interval):
		}
	}
}
