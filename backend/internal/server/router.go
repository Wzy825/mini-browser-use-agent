package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"

	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"

	"github.com/gin-gonic/gin"
)

// Deps 是路由层的外部依赖。
// 除评测查询使用空存储外，未接入的业务能力返回 501。
type Deps struct {
	// Agent 执行路由
	Runs *runs.RunHandler

	// 正式服务与任务模块共用 SQLite。独立演示和内存测试使用 Evaluations。
	History         *runs.SQLiteRunRepository
	Evaluations     *evaluation.RunStore
	CaptureFailures bool

	// GET /api/v1/sessions/{id}/tabs
	// 实现方（session 层）持 tabState，调 Response(sessionID) 即可。
	Tabs func(sessionID string) (browser.TabsResp, error)

	// PATCH /api/v1/profiles/{id}
	// 实现方持 browser.ProfileStore，调 browser.RenameProfile(store, projectID, id, req, time.Now())。
	RenameProfile func(projectID, profileID, name string) (browser.RenameProfileResp, error)

	// DELETE /api/v1/profiles/{id}
	// 实现方持 browser.ProfileStore，调 browser.DeleteProfile(store, projectID, id, time.Now())。
	DeleteProfile func(projectID, profileID string) (browser.DeleteProfileResp, error)

	// 会话管理（L2）。nil 时 /sessions 相关路由返回 501。
	Sessions *browser.Manager
	// Profile 存储
	Profiles *browser.FileProfileStore
}

// newRouter 只注册正式服务和只读演示共用的查询接口。
func newRouter(source runSource) *gin.Engine {
	return routerWithLookup(memoryLookup(source))
}

func routerWithLookup(source runLookup, history historyLookup) *gin.Engine {
	gin.SetMode(gin.ReleaseMode) // 等 main.go 统一设置后，这行可删
	r := gin.New()
	r.Use(gin.LoggerWithConfig(gin.LoggerConfig{SkipQueryString: true}), gin.Recovery(), authRequired())
	r.HandleMethodNotAllowed = true

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	methods := []string{http.MethodGet, http.MethodHead}
	r.Match(methods, "/api/evaluations", adapt(overview(history)))
	group := r.Group("/api/runs/:runId")
	group.Match(methods, "/timeline", adapt(withRun(source, timeline)))
	group.Match(methods, "/artifacts", adapt(withRun(source, listArtifacts)))
	group.Match(methods, "/replay", adapt(withRun(source, replay)))
	group.Match(methods, "/evaluation", adapt(withRun(source, evaluate)))
	return r
}

func NewRouterWithRuns(store *evaluation.RunStore) *gin.Engine {
	return NewRouter(Deps{Evaluations: store})
}

func NewRouter(deps ...Deps) *gin.Engine {
	var d Deps
	if len(deps) > 0 {
		d = deps[0]
	}
	var lookup runLookup
	var history historyLookup
	if d.History != nil {
		lookup = d.History.EvaluationSnapshot
		history = d.History.EvaluationHistory
		if d.Sessions != nil {
			d.Sessions.SetRecordingSink(d.archiveRecording)
		}
	} else {
		if d.Evaluations == nil {
			d.Evaluations = &evaluation.RunStore{}
		}
		lookup, history = memoryLookup(d.Evaluations)
	}
	r := routerWithLookup(lookup, history)

	// Agent 执行路由
	if d.Runs != nil {
		r.GET("/workflows", d.Runs.ListWorkflows)
		r.GET("/workflows/:workflowId", d.Runs.GetWorkflow)
		r.POST("/workflows/:workflowId/runs", d.Runs.RunWorkflow)
		r.GET("/workflows/:workflowId/runs", d.Runs.WorkflowHistory)
		r.POST("/runs", d.Runs.CreateRun)
		r.GET("/runs", d.Runs.ListRuns)
		r.GET("/runs/:runId", d.Runs.GetRun)
		r.DELETE("/runs/:runId", d.Runs.DeleteRun)
		r.POST("/runs/:runId/actions", d.Runs.ControlRun)
		r.POST("/runs/:runId/sessions/:sessionId/heartbeat", d.keepRunSession)
		r.POST("/runs/:runId/approvals/:approvalId", d.Runs.DecideApproval)
	} else {
		r.POST("/runs", func(c *gin.Context) {
			notImplemented(c, "Agent Run")
		})
		r.GET("/runs", func(c *gin.Context) {
			notImplemented(c, "Agent Run")
		})
		r.GET("/runs/:runId", func(c *gin.Context) {
			notImplemented(c, "Agent Run")
		})
		r.DELETE("/runs/:runId", func(c *gin.Context) {
			notImplemented(c, "Agent Run")
		})
	}
	r.Match([]string{http.MethodGet, http.MethodHead}, "/api/v1/sessions/:id/recording/file", d.handleRecordingFile)
	r.GET("/api/v1/sessions/:id/tabs", d.handleTabs)
	r.GET("/api/v1/sessions/:id/recording", d.handleRecording)
	r.PATCH("/api/v1/profiles/:id", d.handleRenameProfile)
	r.DELETE("/api/v1/profiles/:id", d.handleDeleteProfile)
	r.POST("/api/v1/sessions", d.handleCreateSession)
	r.GET("/api/v1/sessions/:id", d.handleGetSession)
	r.PATCH("/api/v1/sessions/:id", d.handleStopSession)
	steps := r.Group("/api/v1/sessions/:id")
	if d.History != nil {
		r.Match([]string{http.MethodGet, http.MethodHead}, "/api/runs/:runId/artifacts/screenshots/:step", d.handleScreenshot)
		for _, kind := range []string{"downloads", "files", "recordings"} {
			r.Match([]string{http.MethodGet, http.MethodHead},
				"/api/runs/:runId/artifacts/"+kind+"/:sid/:name", d.handleArtifactFile)
		}
		if d.CaptureFailures {
			steps.Use(exclusiveStep())
		}
	}
	steps.POST("/observe", d.handleObserve)
	steps.POST("/act", d.handleAct)
	r.GET("/api/v1/sessions/:id/live", d.handleLive)
	r.GET("/api/v1/profiles", d.handleListProfiles)
	r.POST("/api/v1/profiles", d.handleCreateProfile)
	r.GET("/api/v1/profiles/:id", d.handleGetProfile)
	r.POST("/api/v1/profiles/:id/restore", d.handleRestoreProfile)
	r.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, gin.H{"error": gin.H{
			"code":      "ROUTE_NOT_FOUND",
			"message":   "路由不存在: " + c.Request.Method + " " + c.Request.URL.Path,
			"retryable": false,
		}})
	})
	r.NoMethod(func(c *gin.Context) {
		c.JSON(http.StatusMethodNotAllowed, gin.H{"error": gin.H{
			"code":      "METHOD_NOT_ALLOWED",
			"message":   "方法不允许: " + c.Request.Method + " " + c.Request.URL.Path,
			"retryable": false,
		}})
	})

	return r
}
func adapt(h http.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, p := range c.Params {
			c.Request.SetPathValue(p.Key, p.Value)
		}
		h(c.Writer, c.Request)
	}
}

// ── tab ────────────────────────────────────────────────

func (d Deps) handleTabs(c *gin.Context) {
	sessionID := c.Param("id")
	if sessionID == "" {
		writeCode(c, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Tabs == nil {
		notImplemented(c, "tab 枚举")
		return
	}
	resp, err := d.Tabs(sessionID)
	if err != nil {
		writeCodeError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (d Deps) handleRecording(c *gin.Context) {
	sessionID := c.Param("id")
	if sessionID == "" {
		writeCode(c, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	_, format, size, ok := browser.SessionRecordingFile(sessionID)
	if !ok {
		c.JSON(http.StatusOK, browser.RecordingUnavailable(sessionID))
		return
	}
	c.JSON(http.StatusOK, browser.RecordingResp{
		SessionID: sessionID,
		Recording: &browser.RecordingRef{
			RecordingID: sessionID + "_recording",
			SessionID:   sessionID,
			Status:      browser.RecordingCompleted,
			Format:      format,
			Ref:         "/api/v1/sessions/" + url.PathEscape(sessionID) + "/recording/file",
			Size:        size,
			Producer:    browser.RecordingProducerBrowser,
		},
	})
}

func (d Deps) handleRecordingFile(c *gin.Context) {
	sessionID := c.Param("id")
	if sessionID == "" {
		writeCode(c, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	path, format, _, ok := browser.SessionRecordingFile(sessionID)
	if !ok {
		writeError(c.Writer, http.StatusNotFound, browser.ErrRecordingUnavailable, "录像不存在")
		return
	}
	contentType := "video/mp4"
	if format == "gif" {
		contentType = "image/gif"
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Content-Type", contentType)
	c.File(path)
}

func (d Deps) handleRenameProfile(c *gin.Context) {
	profileID := c.Param("id")
	if profileID == "" {
		writeCode(c, browser.ErrInvalidInput, "Profile 编号不能为空")
		return
	}
	if d.RenameProfile == nil {
		notImplemented(c, "Profile 改名")
		return
	}

	var req browser.RenameProfileReq
	body := http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		writeCode(c, browser.ErrInvalidInput, "请求体不是合法 JSON")
		return
	}
	if _, err := browser.ValidateProfileName(req.Name); err != nil {
		writeCodeError(c, err)
		return
	}

	resp, err := d.RenameProfile(projectID(c), profileID, req.Name)
	if err != nil {
		writeCodeError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

func (d Deps) handleDeleteProfile(c *gin.Context) {
	profileID := c.Param("id")
	if profileID == "" {
		writeCode(c, browser.ErrInvalidInput, "Profile 编号不能为空")
		return
	}
	if d.DeleteProfile == nil {
		notImplemented(c, "Profile 删除")
		return
	}
	resp, err := d.DeleteProfile(projectID(c), profileID)
	if err != nil {
		writeCodeError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

// ── 出口 ───────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		log.Printf("encode JSON: %v", err)
		status = http.StatusInternalServerError
		body = []byte(`{"code":"ENCODING_FAILED","message":"响应编码失败"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		log.Printf("write JSON: %v", err)
	}
}

func writeCodeError(c *gin.Context, err error) {
	var ce *browser.CodeError
	if errors.As(err, &ce) {
		writeCode(c, ce.Code, ce.Message)
		return
	}
	c.JSON(http.StatusInternalServerError, map[string]any{
		"error": map[string]any{
			"code":      "INTERNAL",
			"message":   "internal: " + err.Error(),
			"retryable": false,
		},
	})
}

func writeCode(c *gin.Context, code, message string) {
	c.JSON(statusForCode(code), browser.NewErrorResp(code, message, "", "", nil))
}
func statusForCode(code string) int {
	switch code {
	case browser.ErrSessionNotFound, browser.ErrTabNotFound, browser.ErrProfileNotFound:
		return http.StatusNotFound
	case browser.ErrInvalidInput, browser.ErrProfileNameInvalid:
		return http.StatusBadRequest
	case browser.ErrUnauthorized:
		return http.StatusUnauthorized
	case browser.ErrTabLimitExceeded, browser.ErrProfileInUse:
		return http.StatusConflict
	default:
		return http.StatusOK
	}
}

func notImplemented(c *gin.Context, what string) {
	c.JSON(http.StatusNotImplemented, map[string]any{
		"error": map[string]any{
			"code":      "NOT_IMPLEMENTED",
			"message":   what + " 还没接:Deps 里对应字段为 nil。路由已就位,接上即可用。",
			"retryable": false,
		},
	})
}

func projectID(c *gin.Context) string {
	if v, ok := c.Get(ctxProjKey); ok {
		if s, _ := v.(string); s != "" {
			return s
		}
	}
	return ""
}
