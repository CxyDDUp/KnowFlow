package httpapi

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
)

func (a *API) allow(c *gin.Context, route, subject string, quota int, public bool) bool {
	wait, err := a.Limits.Allow(c.Request.Context(), route, subject, quota, public)
	if err != nil {
		reject(c, 503, "service_unavailable")
		return false
	}
	if wait > 0 {
		c.Header("Retry-After", strconv.Itoa(wait))
		c.AbortWithStatusJSON(429, gin.H{"error": "rate_limited", "retry_after": wait})
		return false
	}
	return true
}
func (a *API) protect(c *gin.Context) {
	path := c.FullPath()
	switch {
	case c.Request.Method == "GET":
		if !a.allow(c, "read:"+path, c.ClientIP(), 600, true) {
			return
		}
	case strings.HasSuffix(path, "/auth/refresh"):
		if !a.allow(c, "refresh", c.ClientIP(), 60, false) {
			return
		}
	case strings.HasSuffix(path, "/auth/login"):
		if !a.allow(c, "login-ip", c.ClientIP(), 180, false) {
			return
		}
	case path == "/api/v1/users":
		if !a.allow(c, "register", c.ClientIP(), 180, true) {
			return
		}
	}
	c.Next()
}
