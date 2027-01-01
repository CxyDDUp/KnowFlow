package httpapi

import (
	"net/http"
	"sync/atomic"

	"github.com/gin-gonic/gin"
)

type Router struct {
	engine   *gin.Engine
	draining atomic.Bool
}

func (r *Router) ServeHTTP(
	w http.ResponseWriter,
	req *http.Request,
) {

	r.engine.ServeHTTP(w, req)
}

func (r *Router) BeginDrain() {

	r.draining.Store(true)
}

func (r *Router) admit(c *gin.Context) {

	// 1. 正常运行，继续处理请求
	if !r.draining.Load() {

		c.Next()

		return
	}

	// 2. 已经进入停机准备状态
	switch c.FullPath() {

	case "/livez", "":

		c.Next()

	case "/readyz":

		c.AbortWithStatusJSON(
			http.StatusServiceUnavailable,
			gin.H{
				"status": "not_ready",
			},
		)

	default:

		c.AbortWithStatusJSON(
			http.StatusServiceUnavailable,
			gin.H{
				"error": "service_unavailable",
			},
		)
	}
}
