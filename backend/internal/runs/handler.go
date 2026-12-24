package runs

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

type RunHandler struct {
	service *RunService
}

func NewRunHandler(service *RunService) *RunHandler {
	return &RunHandler{
		service: service,
	}
}

func (h *RunHandler) CreateRun(c *gin.Context) {
	var req CreateRunRequest

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "invalid request body",
		})
		return
	}

	resp, err := h.service.CreateRun(
		c.Request.Context(),
		req,
	)
	if err != nil {
		if errors.Is(err, ErrInvalidGoal) || errors.Is(err, ErrInvalidStartURL) {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": err.Error(),
			})
			return
		}

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "internal server error",
		})
		return
	}
	c.JSON(http.StatusAccepted, resp)
}

func (h *RunHandler) GetRun(c *gin.Context) {
	runID := c.Param("runId")

	if runID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "runId is required",
		})
		return
	}

	resp, err := h.service.GetRun(
		c.Request.Context(),
		runID,
	)

	if err != nil {
		if errors.Is(err, ErrRunNotFound) {
			c.JSON(http.StatusNotFound, gin.H{
				"error": "run not found",
			})
			return
		}

		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "internal server error",
		})
		return
	}

	c.JSON(http.StatusOK, resp)
}

func (h *RunHandler) ListRuns(c *gin.Context) {
	resq, err := h.service.ListRuns(
		c.Request.Context(),
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"error": "internal server error",
		})
		return
	}

	c.JSON(http.StatusOK, resq)
}

func (h *RunHandler) DeleteRun(c *gin.Context) {
	err := h.service.DeleteRun(c.Request.Context(), c.Param("runId"))

	if errors.Is(err, ErrRunNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	c.Status(http.StatusNoContent)
}