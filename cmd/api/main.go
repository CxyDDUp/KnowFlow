package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/CxyDDUp/KnowFlow/internal/httpapi"
	"github.com/CxyDDUp/KnowFlow/internal/identity"
	"github.com/CxyDDUp/KnowFlow/internal/platform/config"
	"github.com/gin-gonic/gin"
)

func main() {
	demoUser := flag.String("demo-user", "", "register a temporary user")
	flag.Parse()
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		logger.Error("config.invalid", "error", err)
		os.Exit(1)
	}
	if err := run(cfg, *demoUser, logger); err != nil {
		logger.Error("http.failed", "error", err)
		os.Exit(1)
	}
}

func run(cfg config.Config, demoUser string, logger *slog.Logger) error {
	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	users := identity.NewService(identity.NewStore())
	if demoUser != "" {
		if _, err := users.Register(stopCtx, demoUser); err != nil {
			return errors.New("demo user registration failed")
		}
	}

	ready := func(ctx context.Context) error { return ctx.Err() }
	router, err := httpapi.NewRouterWithLogger(users, ready, logger)
	if err != nil {
		return err
	}

	// Bind synchronously so a busy port fails before we log "http.listening".
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	return serve(stopCtx, ln, router, cfg, logger)
}
