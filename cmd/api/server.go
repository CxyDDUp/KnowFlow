package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/httpapi"
	"github.com/CxyDDUp/KnowFlow/internal/platform/config"
)

func newServer(cfg config.Config, handler http.Handler) *http.Server {
	return &http.Server{
		Addr: cfg.Addr, Handler: handler,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
	}
}

func serve(stopCtx context.Context, ln net.Listener, router *httpapi.Router, cfg config.Config, logger *slog.Logger) error {
	server := newServer(cfg, router)
	result := make(chan error, 1)
	go func() { result <- server.Serve(ln) }()
	logger.Info("http.listening", "addr", ln.Addr().String())
	select {
	case err := <-result:
		return errors.Join(err, server.Close())
	case <-stopCtx.Done():
	}

	// Fail readiness before closing the listener so upstreams can remove this instance.
	router.BeginDrain()
	logger.Info("http.draining", "delay", cfg.DrainDelay.String())
	if cfg.DrainDelay > 0 {
		select {
		case err := <-result:
			return errors.Join(err, server.Close())
		case <-time.After(cfg.DrainDelay):
		}
	}

	// The signal context is already canceled. In-flight requests have their own deadlines.
	ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	logger.Info("http.shutting_down", "timeout", cfg.ShutdownTimeout.String())
	err := server.Shutdown(ctx)
	if err != nil {
		logger.Error("http.forced_close")
		err = errors.Join(err, server.Close())
	}
	if serveErr := <-result; !errors.Is(serveErr, http.ErrServerClosed) {
		err = errors.Join(err, serveErr)
	}
	if err == nil {
		logger.Info("http.stopped")
	}
	return err
}
