package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/CxyDDUp/KnowFlow/internal/account"
	"github.com/CxyDDUp/KnowFlow/internal/article"
	"github.com/CxyDDUp/KnowFlow/internal/comment"
	"github.com/CxyDDUp/KnowFlow/internal/counter"
	"github.com/CxyDDUp/KnowFlow/internal/feed"
	"github.com/CxyDDUp/KnowFlow/internal/identity"
	"github.com/CxyDDUp/KnowFlow/internal/knowledge"
	"github.com/CxyDDUp/KnowFlow/internal/media"
	"github.com/CxyDDUp/KnowFlow/internal/platform/database"
	"github.com/CxyDDUp/KnowFlow/internal/platform/limit"
	"github.com/CxyDDUp/KnowFlow/internal/reaction"
	"github.com/CxyDDUp/KnowFlow/internal/search"
	"github.com/CxyDDUp/KnowFlow/internal/social"
	"github.com/gin-gonic/gin"
)

type API struct {
	Knowledge    knowledge.Service
	Search       search.Store
	Limits       *limit.Limiter
	LoginQuota   int
	Feeds        feed.Store
	Counters     counter.Store
	Social       social.Store
	Reactions    reaction.Store
	Comments     comment.Store
	Media        media.Store
	Articles     article.Store
	Accounts     account.Accounts
	Sessions     *account.Sessions
	SecureCookie bool
}

func (a *API) routes(r *gin.Engine) {
	v := r.Group("/api/v1")
	v.Use(func(c *gin.Context) {
		budget := 4 * time.Second
		if strings.HasSuffix(c.FullPath(), "/ask") {
			budget = 35 * time.Second
			_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(budget))
		}
		if strings.Contains(c.FullPath(), "/media/:id") {
			budget = 3 * time.Minute
			_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(budget))
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), budget)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	v.Use(func(c *gin.Context) {
		c.Next()
		if c.Request.Method != "GET" && c.Writer.Status() < 300 && a.Feeds.Cache != nil {
			path := c.FullPath()
			if strings.Contains(path, "/following/") || strings.HasSuffix(path, "/publish") || strings.HasSuffix(path, "/withdraw") || strings.HasSuffix(path, "/restore") || strings.HasSuffix(path, "/delete") {
				a.Feeds.Cache.Invalidate(c.Request.Context())
			}
		}
	})
	v.Use(a.protect)
	v.POST("/users", a.register)
	v.POST("/auth/login", a.login)
	v.POST("/auth/refresh", a.refresh)
	v.GET("/users/:id", a.profile)
	me := v.Group("/me", a.required)
	a.articleRoutes(v, me)
	me.POST("/articles/:id/ask", a.ask)
	me.GET("/answers/:id", a.history)
	a.mediaRoutes(v, me)
	a.commentRoutes(v)
	a.reactionRoutes(v, me)
	a.socialRoutes(v, me)
	v.GET("/articles/:id/summary", a.summary)
	v.GET("/search", a.search(false))
	v.GET("/search/suggest", a.search(true))
	v.GET("/feed/latest", a.feed("latest"))
	v.GET("/feed/hot", a.feed("hot"))
	me.GET("/feed", a.feed("following"))
	me.GET("", a.profile)
	me.PATCH("", a.edit)
	me.GET("/sessions", a.devices)
	me.DELETE("/sessions/:device", a.logout)
	me.DELETE("/sessions", a.logout)
}

func reject(c *gin.Context, status int, code string) {
	c.AbortWithStatusJSON(status, gin.H{"error": code})
}

func failed(c *gin.Context, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, knowledge.Changed):
		reject(c, 409, "version_changed")
	case errors.Is(err, knowledge.BadQuestion):
		reject(c, 400, "invalid_question")
	case errors.Is(err, knowledge.Quota):
		reject(c, 503, "quota_exhausted")
	case errors.Is(err, knowledge.NoProvider):
		reject(c, 503, "provider_unavailable")
	case errors.Is(err, knowledge.Preparing):
		reject(c, 503, "index_preparing")
	case errors.Is(err, search.Invalid):
		reject(c, 400, "invalid_search")
	case errors.Is(err, search.Unavailable):
		reject(c, 503, "search_unavailable")
	case errors.Is(err, feed.Busy):
		reject(c, 503, "service_unavailable")
	case errors.Is(err, social.Invalid):
		reject(c, 400, "invalid_follow")
	case errors.Is(err, reaction.ErrInvalid):
		reject(c, 400, "invalid_reaction")
	case errors.Is(err, reaction.ErrConflict):
		reject(c, 409, "operation_conflict")
	case errors.Is(err, reaction.ErrQueue):
		reject(c, 503, "queue_unavailable")
	case errors.Is(err, comment.Invalid):
		reject(c, 400, "invalid_comment")
	case errors.Is(err, comment.Conflict):
		reject(c, 409, "operation_conflict")
	case errors.Is(err, comment.Forbidden):
		reject(c, 403, "forbidden")
	case errors.Is(err, media.Invalid):
		reject(c, 400, "invalid_media")
	case errors.Is(err, media.Busy):
		reject(c, 409, "media_busy")
	case errors.Is(err, media.Unavailable):
		reject(c, 503, "media_unavailable")
	case errors.Is(err, article.Invalid):
		reject(c, 400, "invalid_article")
	case errors.Is(err, article.Conflict):
		reject(c, 409, "article_conflict")
	case errors.Is(err, account.ErrAuth):
		reject(c, 401, "unauthorized")
	case errors.Is(err, account.ErrPassword):
		reject(c, 400, "invalid_password")
	case errors.Is(err, identity.ErrInvalidUsername):
		reject(c, 400, "invalid_username")
	case errors.Is(err, identity.ErrUsernameTaken):
		reject(c, 409, "username_taken")
	case errors.Is(err, sql.ErrNoRows):
		reject(c, 404, "not_found")
	case errors.Is(err, account.ErrSessions), database.Unavailable(err), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		reject(c, 503, "service_unavailable")
	default:
		reject(c, 500, "internal_error")
	}
	return true
}

func readJSON(c *gin.Context, in any, max int64) bool {
	if !acceptsRegisterJSON(c.Request) {
		reject(c, 415, "unsupported_media_type")
		return false
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, max)
	if err := c.ShouldBindWith(in, registerJSON{}); err != nil {
		var size *http.MaxBytesError
		if errors.As(err, &size) {
			reject(c, 413, "body_too_large")
		} else {
			reject(c, 400, "invalid_json")
		}
		return false
	}
	return true
}

func (a *API) required(c *gin.Context) {
	raw, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok {
		reject(c, 401, "unauthorized")
		return
	}
	claims, err := a.Sessions.Authorize(c.Request.Context(), raw)
	if failed(c, err) {
		return
	}
	if c.Request.Method != "GET" {
		path := c.FullPath()
		switch {
		case strings.Contains(path, "/reactions/"), strings.Contains(path, "/comments"), strings.Contains(path, "/following/"):
			if !a.allow(c, "interact", claims.Subject, 120, false) {
				return
			}
		case strings.HasSuffix(path, "/ask"):
			if !a.allow(c, "ask", claims.Subject, 10, false) {
				return
			}
		}
	}
	c.Set("claims", claims)
	c.Next()
}

func actor(c *gin.Context) account.Claims { return c.MustGet("claims").(account.Claims) }
