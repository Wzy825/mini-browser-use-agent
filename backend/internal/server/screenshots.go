package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strconv"
	"sync"
	"time"

	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"

	"github.com/gin-gonic/gin"
)

// 截图完成前禁止同一会话的下一步改变页面。不同会话仍可并行。
func exclusiveStep() gin.HandlerFunc {
	var active sync.Map
	return func(c *gin.Context) {
		id := c.Param("id")
		if _, busy := active.LoadOrStore(id, true); busy {
			c.Abort()
			writeHistoryError(c.Writer, runs.ErrExecutionResultConflict)
			return
		}
		defer active.Delete(id)
		c.Next()
	}
}

func hasScreenshot(files []browser.ArtifactRef) bool {
	for _, f := range files {
		if f.Type == string(evaluation.ArtifactScreenshot) {
			return true
		}
	}
	return false
}

// 先保存失败回执。截图失败只记日志，原始错误仍交给调用方。
func (d Deps) captureFailure(ctx context.Context, s *browser.Session, id string, step int) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	data, err := s.CaptureScreenshot(ctx)
	if err == nil {
		err = d.History.SaveFailureScreenshot(ctx, id, s.ID, step, data)
	}
	if err != nil {
		log.Printf("failure screenshot run=%q step=%d: %v", id, step, err)
	}
}

func (d Deps) handleScreenshot(c *gin.Context) {
	step, err := strconv.ParseUint(c.Param("step"), 10, 31)
	if err != nil || step == 0 {
		writeError(c.Writer, http.StatusBadRequest, "INVALID_STEP_NO", "请提供一个正整数步号")
		return
	}
	data, err := d.History.FailureScreenshot(c.Request.Context(), c.Param("runId"), int(step))
	if errors.Is(err, runs.ErrScreenshotNotFound) {
		writeError(c.Writer, http.StatusNotFound, "SCREENSHOT_NOT_FOUND", "未找到该运行步骤的截图")
		return
	}
	if err != nil {
		writeHistoryError(c.Writer, err)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	c.Header("Content-Length", strconv.Itoa(len(data)))
	c.Header("Content-Type", "image/jpeg")
	if c.Request.Method == http.MethodGet {
		c.Data(http.StatusOK, "image/jpeg", data)
	}
}
