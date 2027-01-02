package httpapi

import (
	"crypto/rand"
	"github.com/CxyDDUp/KnowFlow/internal/platform/observe"
	"go.opentelemetry.io/otel/trace"
	"log/slog"
	"net/http"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/platform/requestid"
	"github.com/gin-gonic/gin"
)

func withRequestID(c *gin.Context) {
	// The public client does not choose the ID used in our logs.
	id := rand.Text()
	ctx, span := observe.Start(c.Request.Context(), logMethod(c.Request.Method)+" "+routePath(c))
	defer span.End()
	if sc := span.SpanContext(); sc.IsValid() {
		id = sc.TraceID().String() + sc.SpanID().String()
	}
	ctx = requestid.With(ctx, id)
	c.Request = c.Request.WithContext(ctx)
	c.Header("X-Request-ID", id)
	c.Next()
}

func routePath(c *gin.Context) string {
	if path := c.FullPath(); path != "" {
		return path
	}
	return "unmatched"
}

func logMethod(method string) string {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodHead, http.MethodOptions:
		return method
	default:
		return "OTHER"
	}
}

func accessLog(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		ctx := c.Request.Context()
		method := logMethod(c.Request.Method)
		path := routePath(c)
		completed := false

		// Also run when net/http must interrupt a partially written response.
		defer func() {
			elapsed := time.Since(start)
			status := c.Writer.Status()
			if !completed && !c.Writer.Written() {
				status = 0 // No response was committed. Never report a fictitious 200.
			}

			interrupted := !completed || ctx.Err() != nil || c.GetBool("streamInterrupted")
			observe.HTTP(trace.SpanFromContext(ctx), path, method, status, elapsed, interrupted)
			level := slog.LevelInfo
			switch {
			case interrupted || status >= 500:
				level = slog.LevelError
			case status >= 400:
				level = slog.LevelWarn
			}

			logger.Log(ctx, level, "http.access",
				"request_id", requestid.From(ctx),
				"method", method,
				"path", path,
				"status", status,
				"duration_ms", float64(elapsed)/float64(time.Millisecond),
				"interrupted", interrupted,
			)
		}()

		c.Next()
		completed = true
	}
}

func recoverPanic(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			p := recover()
			if p == nil {
				return
			}
			c.Abort()
			if p == http.ErrAbortHandler {
				panic(http.ErrAbortHandler)
			}

			ctx := c.Request.Context()
			written := c.Writer.Written()
			logger.ErrorContext(ctx, "http.panic",
				"request_id", requestid.From(ctx),
				"path", routePath(c),
				"response_written", written,
			)
			if written {
				// A second JSON body would corrupt the original response.
				panic(http.ErrAbortHandler)
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal_error"})
		}()

		c.Next()
	}
}
