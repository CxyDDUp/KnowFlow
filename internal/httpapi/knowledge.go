package httpapi

import (
	"errors"
	"github.com/CxyDDUp/KnowFlow/internal/knowledge"
	"github.com/gin-gonic/gin"
)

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

func (a *API) history(c *gin.Context) {
	id := c.Param("id")
	if !validID(id) {
		reject(c, 400, "invalid_id")
		return
	}
	answer, err := a.Knowledge.History(c.Request.Context(), actor(c).Subject, id)
	if errors.Is(err, knowledge.Changed) {
		c.JSON(409, gin.H{"error": "version_changed", "version": answer.Version})
		return
	}
	if !failed(c, err) {
		c.JSON(200, answer)
	}
}

func (a *API) ask(c *gin.Context) {
	var q knowledge.Question
	if !readJSON(c, &q, 16<<10) {
		return
	}
	id := c.Param("id")
	if !validID(id) {
		reject(c, 400, "invalid_id")
		return
	}
	ctx := c.Request.Context()
	answerID, err := a.Articles.IDs.Next(ctx)
	if failed(c, err) {
		return
	}
	answer, err := a.Knowledge.Ask(ctx, actor(c).Subject, id, answerID, q)
	if failed(c, err) {
		return
	}
	c.Header("Content-Type", "text/event-stream; charset=utf-8")
	c.Header("X-Accel-Buffering", "no")
	send := func(kind string, v any) bool {
		if ctx.Err() != nil {
			return false
		}
		if err := a.Knowledge.Current(ctx, id, q.Version); err != nil {
			c.Set("streamInterrupted", true)
			c.SSEvent("interrupted", gin.H{"error": "content_unavailable"})
			c.Writer.Flush()
			return false
		}
		c.SSEvent(kind, v)
		c.Writer.Flush()
		return true
	}
	if !send("sources", gin.H{"id": answer.ID, "citations": answer.Citations, "version": answer.Version}) {
		return
	}
	for runes := []rune(answer.Text); len(runes) > 0; {
		n := min(64, len(runes))
		if !send("delta", gin.H{"text": string(runes[:n])}) {
			return
		}
		runes = runes[n:]
	}
	send("done", gin.H{"id": answer.ID, "usage": answer.Usage})
}
