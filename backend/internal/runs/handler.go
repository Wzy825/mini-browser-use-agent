package runs

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"minibrowser/backend/internal/agent"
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

func (h *RunHandler) ControlRun(c *gin.Context) {
	var req struct {
		Action agent.ControlAction `json:"action"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || (req.Action != agent.ControlActionPause && req.Action != agent.ControlActionResume && req.Action != agent.ControlActionStop && req.Action != agent.ControlActionTakeover && req.Action != agent.ControlActionRelease) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported action"})
		return
	}
	h.submitControl(c, req.Action, nil, nil)
}

func (h *RunHandler) DecideApproval(c *gin.Context) {
	var req struct {
		Decision agent.ControlAction `json:"decision"`
		Reason   *string             `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.Decision != agent.ControlActionApprove && req.Decision != agent.ControlActionReject {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected approve or reject"})
		return
	}
	approval := c.Param("approvalId")
	h.submitControl(c, req.Decision, &approval, req.Reason)
}

func (h *RunHandler) submitControl(c *gin.Context, action agent.ControlAction, approval, reason *string) {
	id, err := h.service.requestDecision(c.Request.Context(), c.Param("runId"), action, approval, reason)
	if errors.Is(err, ErrRunNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "run not found"})
		return
	}
	if errors.Is(err, ErrExecutionResultConflict) {
		c.JSON(http.StatusConflict, gin.H{"error": gin.H{"code": "INVALID_RUN_STATE", "message": "invalid run state or pending action"}})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"runId": c.Param("runId"), "requestId": id, "action": action, "accepted": true, "status": "accepted"})
}
