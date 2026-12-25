package server

import (
	"github.com/gin-gonic/gin"
	"net/http"
)

// Renew idle time only while this run still owns the session.
func (d Deps) keepRunSession(c *gin.Context) {
	if d.History == nil || d.Sessions == nil {
		notImplemented(c.Writer, "Agent Run Session")
		return
	}
	id := c.Param("sessionId")
	ok, err := d.History.IsLiveSession(c.Request.Context(), c.Param("runId"), id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "run lookup failed"})
		return
	}
	if !ok {
		c.JSON(http.StatusConflict, gin.H{"error": "session is not bound to an active run"})
		return
	}
	session, err := d.Sessions.Get(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "session unavailable"})
		return
	}
	session.Touch()
	c.JSON(http.StatusOK, gin.H{"active": true})
}
