package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/httpapi"
	"github.com/CxyDDUp/KnowFlow/internal/identity"
)

func main() {

	demoUser := flag.String(
		"demo-user",
		"",
		"register a temporary user",
	)

	flag.Parse()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// 1. 创建用户仓库
	store := identity.NewStore()

	// 2. 注入用户业务服务
	users := identity.NewService(store)

	// 3. 可选的本地演示用户
	if *demoUser != "" {

		_, err := users.Register(
			context.Background(),
			*demoUser,
		)

		if err != nil {
			logger.Error("demo_user.registration_failed")
			os.Exit(1)
		}
	}

	// 4. 当前内存仓库初始化完成即可就绪
	ready := func(ctx context.Context) error {
		return ctx.Err()
	}

	// 5. 创建路由器
	router, err := httpapi.NewRouterWithLogger(
		users,
		ready,
		logger,
	)

	if err != nil {
		logger.Error("http.router_failed")
		os.Exit(1)
	}

	// 6. 配置 HTTP 服务器
	server := &http.Server{
		Addr:              "127.0.0.1:8080",
		Handler:           router,
		ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	logger.Info("http.starting", "addr", server.Addr)

	// 7. 启动 HTTP 服务
	if err := server.ListenAndServe(); err != nil &&
		!errors.Is(err, http.ErrServerClosed) {

		logger.Error("http.listen_failed", "addr", server.Addr)
		os.Exit(1)
	}
}
