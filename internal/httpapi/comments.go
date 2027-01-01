package httpapi

import (
	"github.com/CxyDDUp/KnowFlow/internal/comment"
	"github.com/gin-gonic/gin"
)

func (a *API) commentRoutes(v *gin.RouterGroup) {
	group := v.Group("/articles/:id/comments")
	group.Use(func(c *gin.Context) {
		if !validID(c.Param("id")) {
			reject(c, 400, "invalid_id")
			return
		}
		c.Next()
	})
	group.GET("", func(c *gin.Context) {
		after := c.Query("after")
		if after != "" && !validID(after) {
			reject(c, 400, "invalid_cursor")
			return
		}
		p, err := a.Comments.List(c.Request.Context(), c.Param("id"), after)
		if !failed(c, err) {
			c.JSON(200, p)
		}
	})
	group.POST("", a.required, func(c *gin.Context) {
		var in comment.Input
		if !readJSON(c, &in, 32<<10) {
			return
		}
		if in.Reply != "" && !validID(in.Reply) {
			reject(c, 400, "invalid_reply")
			return
		}
		id, err := a.Comments.Add(c.Request.Context(), c.Param("id"), actor(c).Subject, in)
		if !failed(c, err) {
			c.JSON(201, gin.H{"id": id})
		}
	})
	group.DELETE("/:comment", a.required, func(c *gin.Context) {
		id := c.Param("comment")
		if !validID(id) {
			reject(c, 400, "invalid_id")
			return
		}
		err := a.Comments.Remove(c.Request.Context(), c.Param("id"), id, actor(c).Subject)
		if !failed(c, err) {
			c.Status(204)
		}
	})
}
