package httpapi

import "github.com/gin-gonic/gin"

func (a *API) summary(c *gin.Context) {
	id := c.Param("id")
	if !validID(id) {
		reject(c, 400, "invalid_id")
		return
	}
	summary, err := a.Knowledge.Summary(c.Request.Context(), id)
	if !failed(c, err) {
		c.JSON(200, summary)
	}
}
