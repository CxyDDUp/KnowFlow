package httpapi

import (
	"github.com/CxyDDUp/KnowFlow/internal/search"
	"github.com/gin-gonic/gin"
)

func (a *API) search(suggest bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		q := search.Query{Text: c.Query("q"), Tag: c.Query("tag"), Rank: c.Query("rank"), Suggest: suggest}
		result, err := a.Search.Search(c.Request.Context(), q, c.Query("cursor"))
		if !failed(c, err) {
			c.JSON(200, result)
		}
	}
}
