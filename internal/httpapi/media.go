package httpapi

import (
	"github.com/CxyDDUp/KnowFlow/internal/media"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"strconv"
)

func (a *API) mediaRoutes(v, me *gin.RouterGroup) {
	me.POST("/articles/:id/uploads", func(c *gin.Context) {
		var spec media.Spec
		if !readJSON(c, &spec, 4096) {
			return
		}
		id := c.Param("id")
		if !validID(id) {
			reject(c, 400, "invalid_id")
			return
		}
		ticket, err := a.Media.Issue(c.Request.Context(), actor(c).Subject, id, spec)
		if !failed(c, err) {
			c.JSON(201, ticket)
		}
	})
	me.POST("/media/:id/complete", func(c *gin.Context) {
		id := c.Param("id")
		if !validID(id) {
			reject(c, 400, "invalid_id")
			return
		}
		err := a.Media.Complete(c.Request.Context(), actor(c).Subject, id)
		if !failed(c, err) {
			c.JSON(200, gin.H{"path": media.Path + id})
		}
	})
	me.GET("/media/:id", a.readMedia(true))
	v.GET("/media/:id", a.readMedia(false))
}
func (a *API) readMedia(private bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.Param("id")
		if !validID(id) {
			reject(c, 400, "invalid_id")
			return
		}
		var owner string
		if private {
			owner = actor(c).Subject
		}
		obj, spec, err := a.Media.Read(c.Request.Context(), id, owner)
		if failed(c, err) {
			return
		}
		defer obj.Close()
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Type", spec.MIME)
		c.Header("Content-Length", strconv.FormatInt(spec.Size, 10))
		c.Status(200)
		if _, err = io.CopyN(c.Writer, obj, spec.Size); err != nil {
			panic(http.ErrAbortHandler)
		}
	}
}
