package httpapi

import "github.com/gin-gonic/gin"

func cursor(c *gin.Context) string {
	before := c.DefaultQuery("before", "9223372036854775807")
	if !validID(before) {
		reject(c, 400, "invalid_cursor")
		return ""
	}
	return before
}

func (a *API) socialRoutes(v, me *gin.RouterGroup) {
	me.GET("/following/:id", func(c *gin.Context) {
		if !validID(c.Param("id")) {
			reject(c, 400, "invalid_id")
			return
		}
		var active bool
		err := a.Social.DB.QueryRowContext(c.Request.Context(), "SELECT EXISTS(SELECT 1 FROM follows WHERE follower=? AND author=? AND active)", actor(c).Subject, c.Param("id")).Scan(&active)
		if !failed(c, err) {
			c.JSON(200, gin.H{"active": active})
		}
	})
	me.PUT("/following/:id", func(c *gin.Context) {
		var in struct {
			Active *bool `json:"active"`
		}
		if !readJSON(c, &in, 4096) {
			return
		}
		if !validID(c.Param("id")) || in.Active == nil {
			reject(c, 400, "invalid_follow")
			return
		}
		err := a.Social.Follow(c.Request.Context(), actor(c).Subject, c.Param("id"), *in.Active)
		if !failed(c, err) {
			c.JSON(200, gin.H{"active": *in.Active})
		}
	})
	for _, kind := range []string{"followers", "following"} {
		v.GET("/users/:id/"+kind, func(c *gin.Context) {
			before := cursor(c)
			if before == "" {
				return
			}
			if !validID(c.Param("id")) {
				reject(c, 400, "invalid_id")
				return
			}
			result, err := a.Social.Network(c.Request.Context(), c.Param("id"), before, kind == "followers")
			if !failed(c, err) {
				c.JSON(200, result)
			}
		})
	}
	list := func(following bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			before := cursor(c)
			if before == "" {
				return
			}
			uid := c.Param("id")
			if following {
				uid = actor(c).Subject
			}
			if !validID(uid) {
				reject(c, 400, "invalid_id")
				return
			}
			result, err := a.Social.Publications(c.Request.Context(), uid, before, following)
			if !failed(c, err) {
				for i := range result {
					value, err := a.Counters.Get(c.Request.Context(), result[i].ID)
					if failed(c, err) {
						return
					}
					result[i].Counts = value
				}
				c.JSON(200, gin.H{"items": result})
			}
		}
	}
	v.GET("/users/:id/articles", list(false))
	me.GET("/following/articles", list(true))
	me.GET("/notifications", func(c *gin.Context) {
		before := cursor(c)
		if before == "" {
			return
		}
		result, err := a.Social.Inbox(c.Request.Context(), actor(c).Subject, before)
		if !failed(c, err) {
			c.JSON(200, result)
		}
	})
	me.PUT("/notifications/:id/read", func(c *gin.Context) {
		id := c.Param("id")
		all := id == "all"
		if all {
			var in struct {
				Through string `json:"through"`
			}
			if !readJSON(c, &in, 4096) {
				return
			}
			id = in.Through
		}
		if !validID(id) && !(all && id == "0") {
			reject(c, 400, "invalid_id")
			return
		}
		if !failed(c, a.Social.Mark(c.Request.Context(), actor(c).Subject, id, all)) {
			c.Status(204)
		}
	})
}
