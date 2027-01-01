package httpapi

import (
	"github.com/CxyDDUp/KnowFlow/internal/reaction"
	"github.com/gin-gonic/gin"
)

func (a *API) reactionRoutes(v, me *gin.RouterGroup) {
	me.PUT("/articles/:id/reactions/:kind", func(c *gin.Context) {
		var in struct {
			Operation string `json:"operation_id"`
			Active    *bool  `json:"active"`
		}
		if !readJSON(c, &in, 4096) {
			return
		}
		if !validID(c.Param("id")) || in.Active == nil {
			reject(c, 400, "invalid_reaction")
			return
		}
		result, err := a.Reactions.Submit(c.Request.Context(), reaction.Command{User: actor(c).Subject, Article: c.Param("id"), Kind: c.Param("kind"), Operation: in.Operation, Active: *in.Active})
		if !failed(c, err) {
			c.JSON(202, result)
		}
	})
	me.GET("/operations/:op", func(c *gin.Context) {
		result, err := a.Reactions.Status(c.Request.Context(), actor(c).Subject, c.Param("op"))
		if !failed(c, err) {
			c.JSON(200, result)
		}
	})
	me.GET("/favorites", func(c *gin.Context) {
		before := c.DefaultQuery("before", "9223372036854775807")
		if !validID(before) {
			reject(c, 400, "invalid_cursor")
			return
		}
		list, err := a.Reactions.Favorites(c.Request.Context(), actor(c).Subject, before)
		if !failed(c, err) {
			c.JSON(200, gin.H{"items": list})
		}
	})
	summary := func(private bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			id := c.Param("id")
			if !validID(id) {
				reject(c, 400, "invalid_id")
				return
			}
			uid := "0"
			if private {
				uid = actor(c).Subject
			}
			r, err := a.Reactions.Summary(c.Request.Context(), uid, id)
			if !failed(c, err) {
				c.JSON(200, r)
			}
		}
	}
	v.GET("/articles/:id/reactions", summary(false))
	me.GET("/articles/:id/reactions", summary(true))
}
