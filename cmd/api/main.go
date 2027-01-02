package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"github.com/CxyDDUp/KnowFlow/internal/platform/observe"
	"net/netip"
	"strconv"

	"log/slog"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/account"
	"github.com/CxyDDUp/KnowFlow/internal/article"
	"github.com/CxyDDUp/KnowFlow/internal/comment"
	"github.com/CxyDDUp/KnowFlow/internal/counter"
	"github.com/CxyDDUp/KnowFlow/internal/distribution"
	"github.com/CxyDDUp/KnowFlow/internal/feed"
	"github.com/CxyDDUp/KnowFlow/internal/httpapi"
	"github.com/CxyDDUp/KnowFlow/internal/identity"
	mysqlrepo "github.com/CxyDDUp/KnowFlow/internal/identity/mysql"
	"github.com/CxyDDUp/KnowFlow/internal/knowledge"
	"github.com/CxyDDUp/KnowFlow/internal/media"
	"github.com/CxyDDUp/KnowFlow/internal/platform/config"
	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
	"github.com/CxyDDUp/KnowFlow/internal/platform/limit"
	"github.com/CxyDDUp/KnowFlow/internal/platform/snowflake"
	"github.com/CxyDDUp/KnowFlow/internal/reaction"
	"github.com/CxyDDUp/KnowFlow/internal/search"
	"github.com/CxyDDUp/KnowFlow/internal/social"
	"github.com/gin-gonic/gin"
)

var release = "development"

func main() {
	demoUser := flag.String("demo-user", "", "register a temporary user")
	flag.Parse()
	if os.Getenv("GIN_MODE") == "" {
		gin.SetMode(gin.ReleaseMode)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	logger.Info("api.build", "release", release)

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

	var repo identity.UserRepository
	var api *httpapi.API
	var sqlDB *sql.DB
	ready := func(ctx context.Context) error { return ctx.Err() }
	switch cfg.Store {
	case "memory":
		repo = identity.NewStore()
	case "mysql":
		if demoUser != "" {
			return errors.New("-demo-user requires KNOWFLOW_STORE=memory")
		}
		pool, err := database.Open(stopCtx, cfg.MySQLDSN)
		if err != nil {
			return err
		}
		defer pool.SQL.Close()
		sqlDB = pool.SQL
		checkCtx, cancel := context.WithTimeout(stopCtx, 3*time.Second)
		err = database.Verify(checkCtx, pool.SQL)
		cancel()
		if err != nil {
			return database.ErrSchema
		}
		sessions, err := account.Open(os.Getenv("KNOWFLOW_JWT_KEY"), os.Getenv("KNOWFLOW_REDIS_URL"))
		if err != nil {
			return err
		}
		defer sessions.Close()
		secure := true
		if os.Getenv("KNOWFLOW_LOCAL_HTTP") == "1" {
			if !netip.MustParseAddrPort(cfg.Addr).Addr().IsLoopback() {
				return errors.New("KNOWFLOW_LOCAL_HTTP requires loopback")
			}
			secure = false
		}
		var node int64
		if raw := os.Getenv("KNOWFLOW_NODE"); raw != "" {
			node, err = strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return errors.New("invalid KNOWFLOW_NODE")
			}
		}
		ids, err := snowflake.New(pool.SQL, node)
		if err != nil {
			return err
		}
		objects, err := media.Open()
		if err != nil {
			return err
		}
		reactions := reaction.Store{DB: pool.SQL, IDs: ids}
		switch os.Getenv("KNOWFLOW_REACTION_MODE") {
		case "sync":
			reactions.Sync = true
		case "", "kafka":
			if brokers := os.Getenv("KNOWFLOW_KAFKA_BROKERS"); brokers != "" {
				kafka, err := reaction.Connect(brokers, false)
				if err != nil {
					return err
				}
				defer kafka.Close()
				reactions.Queue = kafka
			}
		default:
			return errors.New("invalid KNOWFLOW_REACTION_MODE")
		}
		cache, err := counter.Open(os.Getenv("KNOWFLOW_REDIS_URL"), os.Getenv("KNOWFLOW_COUNTER_ENCODING"))
		if err != nil {
			return err
		}
		defer cache.R.Close()
		distributionConfig, err := distribution.Load()
		if err != nil {
			return err
		}
		feedCache, err := feed.NewCache(stopCtx, cache.R)
		if err != nil {
			return err
		}
		defer feedCache.Close()
		loginQuota := 10
		if value := os.Getenv("KNOWFLOW_LOGIN_PER_MINUTE"); value != "" {
			loginQuota, err = strconv.Atoi(value)
			if err != nil || loginQuota < 1 || loginQuota > 180 {
				return errors.New("invalid KNOWFLOW_LOGIN_PER_MINUTE")
			}
		}
		var details *article.DetailCache
		if os.Getenv("KNOWFLOW_DETAIL_CACHE") != "off" {
			details, err = article.NewDetailCache()
			if err != nil {
				return err
			}
			defer details.Close()
		}
		api = &httpapi.API{Knowledge: knowledge.Open(pool.SQL), Search: search.Open(pool.SQL, cache.R), Limits: &limit.Limiter{Redis: cache.R}, LoginQuota: loginQuota, Feeds: feed.Store{DB: pool.SQL, Config: distributionConfig, Cache: feedCache},
			Counters:  counter.Store{DB: pool.SQL, Cache: cache, IDs: ids},
			Social:    social.Store{DB: pool.SQL, IDs: ids},
			Reactions: reactions,
			Comments:  comment.Store{DB: pool.SQL, IDs: ids},
			Media:     media.Store{DB: pool.SQL, IDs: ids, Objects: objects}, Articles: article.Store{DB: pool.SQL, IDs: ids, Cache: details}, Accounts: account.Accounts{DB: pool.SQL}, Sessions: sessions, SecureCookie: secure}
		repo = mysqlrepo.Users{DB: pool.ORM}
		ready = func(ctx context.Context) error { return database.Ready(ctx, pool.SQL) }
	default:
		return errors.New("unsupported storage mode")
	}
	closeObserver, err := observe.Open(stopCtx, sqlDB, "api")
	if err != nil {
		return err
	}
	defer closeObserver()
	users := identity.NewService(repo)
	if demoUser != "" {
		if _, err := users.Register(stopCtx, demoUser); err != nil {
			return errors.New("demo user registration failed")
		}
	}

	router, err := httpapi.NewRouterWithLogger(users, ready, logger, api)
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
