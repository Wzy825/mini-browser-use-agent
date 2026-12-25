package runs

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// This template uses the same task and reporting path as a manually created run.
const pageTitleWorkflow = "page-title"

type workflowParameter struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Default  string `json:"default"`
	Required bool   `json:"required"`
}

func workflowTemplate() gin.H {
	return gin.H{
		"workflowId": pageTitleWorkflow, "name": "读取网页标题",
		"parameters": []workflowParameter{
			{"startUrl", "string", "", true}, {"expectedTitle", "string", "", false},
		},
	}
}

func (h *RunHandler) ListWorkflows(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"items": []gin.H{workflowTemplate()}, "total": 1})
}
func knownWorkflow(c *gin.Context) bool {
	if c.Param("workflowId") == pageTitleWorkflow {
		return true
	}
	c.JSON(http.StatusNotFound, gin.H{"error": "workflow not found"})
	return false
}
func (h *RunHandler) GetWorkflow(c *gin.Context) {
	if knownWorkflow(c) {
		c.JSON(http.StatusOK, workflowTemplate())
	}
}

func (h *RunHandler) RunWorkflow(c *gin.Context) {
	if !knownWorkflow(c) {
		return
	}
	var body struct {
		Parameters struct {
			StartURL      string `json:"startUrl"`
			ExpectedTitle string `json:"expectedTitle"`
		} `json:"parameters"`
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil || decoder.Decode(new(any)) != io.EOF || strings.TrimSpace(body.Parameters.StartURL) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "expected parameters with a startUrl and optional expectedTitle"})
		return
	}
	resp, err := h.service.CreateRun(c.Request.Context(), CreateRunRequest{
		WorkflowID: pageTitleWorkflow, Goal: "读取指定网页的标题并报告实际标题", StartURL: body.Parameters.StartURL, ExpectedTitle: body.Parameters.ExpectedTitle,
	})
	if errors.Is(err, ErrInvalidStartURL) {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "create workflow run failed"})
		return
	}
	c.JSON(http.StatusAccepted, resp)
}

type workflowRun struct {
	RunID      string            `json:"runId"`
	Status     RunStatus         `json:"status"`
	CreatedAt  string            `json:"createdAt"`
	Parameters map[string]string `json:"parameters"`
}

func (r *SQLiteRunRepository) WorkflowRuns(ctx context.Context, id string) ([]workflowRun, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT r.run_id,status,created_at,start_url,COALESCE(expected_title,'')
 FROM run_configs JOIN runs r USING(run_id) LEFT JOIN run_expectations USING(run_id)
 WHERE workflow_id=? AND deleted_at IS NULL ORDER BY created_at DESC,r.run_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]workflowRun, 0)
	for rows.Next() {
		var item workflowRun
		var url, title string
		if err = rows.Scan(&item.RunID, &item.Status, &item.CreatedAt, &url, &title); err != nil {
			return nil, err
		}
		item.Parameters = map[string]string{"startUrl": url, "expectedTitle": title}
		items = append(items, item)
	}
	return items, rows.Err()
}
func (h *RunHandler) WorkflowHistory(c *gin.Context) {
	if !knownWorkflow(c) {
		return
	}
	repo, ok := h.service.repo.(interface {
		WorkflowRuns(context.Context, string) ([]workflowRun, error)
	})
	if !ok {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "workflow history unavailable"})
		return
	}
	items, err := repo.WorkflowRuns(c.Request.Context(), pageTitleWorkflow)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "read workflow history failed"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}
