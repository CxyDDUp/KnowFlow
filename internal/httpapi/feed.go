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
		p, err := a.Feeds.Cached(c.Request.Context(), cursor)
		if failed(c, err) {
			return
		}
		ids := make([]string, len(p.Items))
		for i, item := range p.Items {
			ids[i] = item.ID
		}
		totals, err := a.Counters.Batch(c.Request.Context(), ids)
		if failed(c, err) {
			return
		}
		// singleflight may return the same underlying slice to multiple readers.
		items := make([]feed.Card, 0, len(p.Items))
		for _, item := range p.Items {
			if v, ok := totals[item.ID]; ok {
				item.Counts = &v
				items = append(items, item)
			}
		}
		p.Items = items
		c.JSON(200, p)
	}
}
