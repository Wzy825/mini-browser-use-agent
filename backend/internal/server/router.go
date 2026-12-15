package server

import (
	"net/http"

	"minibrowser/backend/internal/runs"

	"github.com/gin-gonic/gin"
)

func NewRouter(runHandler *runs.RunHandler) *gin.Engine {
	router := gin.New()

	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status": "ok",
		})
	})

	router.POST("/runs", runHandler.CreateRun)
	router.GET("/runs/:runId", runHandler.GetRun)

// 	router.GET("/test-slow", func(c *gin.Context) {
//     time.Sleep(100 * time.Second)

//     c.JSON(http.StatusOK, gin.H{
//         "message": "request finished",
//     })
// })

	return router
}
