package httpapi

import (
	"github.com/CxyDDUp/KnowFlow/internal/article"
	"github.com/CxyDDUp/KnowFlow/internal/platform/requestid"
	"github.com/gin-gonic/gin"
	"strconv"
)

func (a *API) articleRoutes(v, me *gin.RouterGroup) {
	v.GET("/articles/:id", a.detail(false))
	me.GET("/articles", a.list)
	me.GET("/articles/:id", a.detail(true))
	me.GET("/articles/:id/versions", a.list)
	me.GET("/articles/:id/versions/:version", a.detail(true))
	me.POST("/articles", a.change("create"))
	me.PUT("/articles/:id", a.change("save"))
	for _, action := range []string{"publish", "withdraw", "restore", "delete"} {
		me.POST("/articles/:id/"+action, a.change(action))
	}
	me.POST("/preview", func(c *gin.Context) {
		var in struct {
			Markdown string `json:"markdown"`
		}
		if !readJSON(c, &in, 7<<20) {
			return
		}
		html, err := article.Render(in.Markdown)
		if !failed(c, err) {
			c.JSON(200, gin.H{"html": html})
		}
	})
}

func (a *API) detail(private bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if !validID(id) {
			reject(c, 400, "invalid_id")
			return
		}
		var owner string
		var version int64
		if private {
			owner = actor(c).Subject
			if v := c.Param("version"); v != "" {
				n, err := strconv.ParseInt(v, 10, 64)
				if err != nil || n <= 0 {
					reject(c, 400, "invalid_version")
					return
				}
				version = n
			}
		}
		d, err := a.Articles.Read(c.Request.Context(), id, owner, version)
		if failed(c, err) {
			return
		}
		if !private {
			ctx := c.Request.Context()
			visit := c.GetHeader("X-Visit-ID")
			if len(visit) > 80 {
				reject(c, 400, "invalid_visit")
				return
			}
			if visit == "" {
				visit = requestid.From(ctx)
			}
			if failed(c, a.Counters.Visit(ctx, id, visit, d.Version)) {
				return
			}
			counts, err := a.Counters.Get(ctx, id)
			if failed(c, err) {
				return
			}
			d.Counts = &counts
		}
		if !failed(c, err) {
			c.JSON(200, d)
		}
	}
}
func (a *API) list(c *gin.Context) {
	id, before := c.Param("id"), c.DefaultQuery("before", "9223372036854775807")
	if id != "" && !validID(id) || !validID(before) {
		reject(c, 400, "invalid_id")
		return
	}
	entries, err := a.Articles.List(c.Request.Context(), actor(c).Subject, id, before)
	if !failed(c, err) {
		c.JSON(200, gin.H{"items": entries})
	}
}
func (a *API) change(action string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var in article.Command
		if !readJSON(c, &in, 7<<20) {
			return
		}
		uid := actor(c).Subject
		ctx := c.Request.Context()
		if action == "create" {
			r, err := a.Articles.Create(ctx, uid, in)
			if !failed(c, err) {
				c.JSON(201, r)
			}
			return
		}
		id := c.Param("id")
		if !validID(id) {
			reject(c, 400, "invalid_id")
			return
		}
		r, err := a.Articles.Apply(ctx, uid, id, action, in)
		if !failed(c, err) {
			c.JSON(200, r)
		}
	}
}
