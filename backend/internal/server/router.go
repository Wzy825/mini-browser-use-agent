package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"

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
	History     *runs.SQLiteRunRepository
	Evaluations *evaluation.RunStore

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
}

// newRouter 只注册正式服务和只读演示共用的查询接口。
func newRouter(source runSource) *gin.Engine {
	return routerWithLookup(memoryLookup(source))
}

func routerWithLookup(source runLookup) *gin.Engine {
	gin.SetMode(gin.ReleaseMode) // 等 main.go 统一设置后，这行可删
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())
	r.HandleMethodNotAllowed = true

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	methods := []string{http.MethodGet, http.MethodHead}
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
	if d.History != nil {
		lookup = d.History.EvaluationSnapshot
	} else {
		if d.Evaluations == nil {
			d.Evaluations = &evaluation.RunStore{}
		}
		lookup = memoryLookup(d.Evaluations)
	}
	r := routerWithLookup(lookup)

	// Agent 执行路由
	if d.Runs != nil {
		r.GET("/workflows", d.Runs.ListWorkflows)
		r.GET("/workflows/:workflowId", d.Runs.GetWorkflow)
		r.POST("/workflows/:workflowId/runs", d.Runs.RunWorkflow)
		r.GET("/workflows/:workflowId/runs", d.Runs.WorkflowHistory)
		r.POST("/runs", d.Runs.CreateRun)
		r.GET("/runs", d.Runs.ListRuns)
		r.GET("/runs/:runId", d.Runs.GetRun)
		r.DELETE("/runs/:runId",d.Runs.DeleteRun)
		r.POST("/runs/:runId/actions", d.Runs.ControlRun)
		r.POST("/runs/:runId/sessions/:sessionId/heartbeat", d.keepRunSession)
		r.POST("/runs/:runId/approvals/:approvalId", d.Runs.DecideApproval)
	} else {
		r.POST("/runs", func(c *gin.Context) {
			notImplemented(c.Writer, "Agent Run")
		})
		r.GET("/runs", func(c *gin.Context) {
			notImplemented(c.Writer, "Agent Run")
		})
		r.GET("/runs/:runId", func(c *gin.Context) {
			notImplemented(c.Writer, "Agent Run")
		})
		r.DELETE("/runs/:runId",func(c *gin.Context) {
			notImplemented(c.Writer, "Agent Run")
		})
	}

	// tab：只读枚举。切换不在这里，走 act{focus_tab}，否则丢了 run_id/step_no。
	r.GET("/api/v1/sessions/:id/tabs", adapt(d.handleTabs))

	// 录像来源：本期恒返回 recording=null + note，不依赖任何实现。
	r.GET("/api/v1/sessions/:id/recording", adapt(d.handleRecording))

	// Profile：改名 / 软删
	r.PATCH("/api/v1/profiles/:id", adapt(d.handleRenameProfile))
	r.DELETE("/api/v1/profiles/:id", adapt(d.handleDeleteProfile))

	// 会话：建 / 查 / 停
	r.POST("/api/v1/sessions", adapt(d.handleCreateSession))
	r.GET("/api/v1/sessions/:id", adapt(d.handleGetSession))
	r.PATCH("/api/v1/sessions/:id", adapt(d.handleStopSession))
	r.POST("/api/v1/sessions/:id/observe", adapt(d.handleObserve))
	r.POST("/api/v1/sessions/:id/act", adapt(d.handleAct))
	r.GET("/api/v1/sessions/:id/live", adapt(d.handleLive))
	// 框架级兜底：404/405 也返回统一 JSON，别让前端拿到 "404 page not found" 纯文本。
	// 这两个码是框架级的，不进浏览器业务码表（不参与 Retryable/KnownCode）。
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

// adapt 把 gin 的路径参数写回标准库 Request，让 http.HandlerFunc 原样工作。
// 依赖 Go 1.22 的 Request.SetPathValue：这样 r.PathValue("id") 在 gin 下也成立。
func adapt(h http.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		for _, p := range c.Params {
			c.Request.SetPathValue(p.Key, p.Value)
		}
		h(c.Writer, c.Request)
	}
}

// ── tab ────────────────────────────────────────────────

func (d Deps) handleTabs(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if sessionID == "" {
		writeCode(w, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Tabs == nil {
		notImplemented(w, "tab 枚举")
		return
	}
	resp, err := d.Tabs(sessionID)
	if err != nil {
		writeCodeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

// ── 录像 ───────────────────────────────────────────────

func (d Deps) handleRecording(w http.ResponseWriter, r *http.Request) {
	sessionID := r.PathValue("id")
	if sessionID == "" {
		writeCode(w, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	writeJSON(w, http.StatusOK, browser.RecordingUnavailable(sessionID))
}

// ── Profile ────────────────────────────────────────────

func (d Deps) handleRenameProfile(w http.ResponseWriter, r *http.Request) {
	profileID := r.PathValue("id")
	if profileID == "" {
		writeCode(w, browser.ErrInvalidInput, "Profile 编号不能为空")
		return
	}
	if d.RenameProfile == nil {
		notImplemented(w, "Profile 改名")
		return
	}

	var req browser.RenameProfileReq
	body := http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(body).Decode(&req); err != nil {
		writeCode(w, browser.ErrInvalidInput, "请求体不是合法 JSON")
		return
	}
	// 先按规则层同一套校验，免得拿明显非法的名字去打扰存储层。
	if _, err := browser.ValidateProfileName(req.Name); err != nil {
		writeCodeError(w, err)
		return
	}

	resp, err := d.RenameProfile(projectID(r), profileID, req.Name)
	if err != nil {
		writeCodeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (d Deps) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	profileID := r.PathValue("id")
	if profileID == "" {
		writeCode(w, browser.ErrInvalidInput, "Profile 编号不能为空")
		return
	}
	if d.DeleteProfile == nil {
		notImplemented(w, "Profile 删除")
		return
	}
	resp, err := d.DeleteProfile(projectID(r), profileID)
	if err != nil {
		writeCodeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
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

// writeCodeError 把业务层的 CodeError 翻成 HTTP。
// 不用 browser.HTTPStatus：它没登记 tab_not_found / profile_not_found，会一律回 200。
func writeCodeError(w http.ResponseWriter, err error) {
	var ce *browser.CodeError
	if errors.As(err, &ce) {
		writeCode(w, ce.Code, ce.Message)
		return
	}
	// 非 CodeError = 我们自己的 bug，按 500 处理（不属于契约里那五个业务状态）。
	// 同样包成对象，形状与业务错误一致。
	writeJSON(w, http.StatusInternalServerError, map[string]any{
		"error": map[string]any{
			"code":      "INTERNAL",
			"message":   "internal: " + err.Error(),
			"retryable": false,
		},
	})
}

func writeCode(w http.ResponseWriter, code, message string) {
	writeJSON(w, statusForCode(code), browser.NewErrorResp(code, message, "", "", nil))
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

// notImplemented：路由已就位、依赖还没接。用 501 明确表示"还没做"，
// 不用 200 + 假错误码（那会让调用方以为成功或以为业务失败）。
// 注意：error 必须是对象，与 writeCode 保持同一形状 —— 否则前端要写两套解析。
func notImplemented(w http.ResponseWriter, what string) {
	writeJSON(w, http.StatusNotImplemented, map[string]any{
		"error": map[string]any{
			"code":      "NOT_IMPLEMENTED",
			"message":   what + " 还没接:Deps 里对应字段为 nil。路由已就位,接上即可用。",
			"retryable": false,
		},
	})
}

// projectID 是"项目作用域"的唯一入口。
// 现在没有鉴权层，一律返回空串，由 deps 实现方按"无项目"处理。
// 鉴权层上线后只改这一个函数（从 token/claims 取），两个调用方一行都不用动。
// 严禁改回 r.URL.Query().Get("project_id")：任何人改一个参数就能跨项目操作 Profile。
func projectID(_ *http.Request) string {
	return ""
}
