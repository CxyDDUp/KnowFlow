package httpapi

import (
	"github.com/CxyDDUp/KnowFlow/internal/feed"
	"github.com/gin-gonic/gin"
)

func (a *API) feed(channel string) gin.HandlerFunc {
	return func(c *gin.Context) {
		var user string
		if channel == "following" {
			user = actor(c).Subject
		}
		cursor, err := feed.Parse(c.Query("cursor"), channel, user)
		if err != nil {
			reject(c, 400, "invalid_cursor")
			return
		}
		p, err := a.Feeds.List(c.Request.Context(), cursor)
		if !failed(c, err) {
			c.JSON(200, p)
		}
	}
}
