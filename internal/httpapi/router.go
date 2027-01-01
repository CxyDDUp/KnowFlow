package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/identity"
	"github.com/gin-gonic/gin"
)

type UsernameChecker interface {
	UsernameAvailable(
		ctx context.Context,
		name string,
	) (bool, error)
}

type UserService interface {
	UsernameChecker

	Register(
		ctx context.Context,
		name string,
	) (identity.User, error)
}

var _ UserService = (*identity.Service)(nil)

type ReadyCheck func(context.Context) error

type handlers struct {
	users UserService
	check ReadyCheck
}

func NewRouter(
	users UserService,
	check ReadyCheck,
) (*Router, error) {
	return NewRouterWithLogger(users, check, slog.Default())
}

func NewRouterWithLogger(
	users UserService,
	check ReadyCheck,
	logger *slog.Logger,
	production ...*API,
) (*Router, error) {
	if logger == nil {
		return nil, errors.New("httpapi: missing logger")
	}
	if users == nil || check == nil {
		return nil, errors.New(
			"httpapi: missing user service or readiness check",
		)
	}

	r := gin.New()

	router := &Router{
		engine: r,
	}

	if err := r.SetTrustedProxies(nil); err != nil {
		return nil, err
	}

	r.HandleMethodNotAllowed = true
	r.RedirectTrailingSlash = false

	r.Use(
		withRequestID,
		accessLog(logger),
		recoverPanic(logger),
	)

	r.Use(func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Next()
	})

	r.Use(router.admit)

	h := handlers{
		users: users,
		check: check,
	}

	r.GET("/livez", live)

	r.GET("/readyz", h.ready)

	r.GET(
		"/api/v1/usernames/availability",
		h.availability,
	)

	if len(production) > 0 && production[0] != nil {
		production[0].routes(r)
	} else {
		r.POST("/api/v1/users", h.register)
	}

	r.NoRoute(func(c *gin.Context) {
		c.JSON(
			http.StatusNotFound,
			gin.H{"error": "not_found"},
		)
	})

	r.NoMethod(func(c *gin.Context) {
		c.JSON(
			http.StatusMethodNotAllowed,
			gin.H{"error": "method_not_allowed"},
		)
	})

	return router, nil
}

func live(c *gin.Context) {

	c.JSON(
		http.StatusOK,
		gin.H{
			"status": "alive",
		},
	)
}

func (h handlers) ready(c *gin.Context) {

	ctx, cancel := context.WithTimeout(
		c.Request.Context(),
		200*time.Millisecond,
	)

	defer cancel()

	err := ctx.Err()

	if err == nil {
		err = h.check(ctx)
	}

	if err != nil || ctx.Err() != nil {

		c.JSON(
			http.StatusServiceUnavailable,
			gin.H{
				"status": "not_ready",
			},
		)

		return
	}

	c.JSON(
		http.StatusOK,
		gin.H{
			"status": "ready",
		},
	)
}

func (h handlers) availability(c *gin.Context) {

	names := c.QueryArray("username")

	if len(names) != 1 {

		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": "invalid_username"},
		)

		return
	}

	ctx, cancel := context.WithTimeout(
		c.Request.Context(),
		time.Second,
	)

	defer cancel()

	free, err := h.users.UsernameAvailable(
		ctx,
		names[0],
	)

	switch {

	case ctx.Err() != nil,
		errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded), errors.Is(err, identity.ErrUnavailable):

		c.JSON(
			http.StatusServiceUnavailable,
			gin.H{"error": "service_unavailable"},
		)

	case errors.Is(err, identity.ErrInvalidUsername):

		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": "invalid_username"},
		)

	case err != nil:

		c.JSON(
			http.StatusInternalServerError,
			gin.H{"error": "internal_error"},
		)

	default:

		c.JSON(
			http.StatusOK,
			gin.H{"available": free},
		)
	}
}
