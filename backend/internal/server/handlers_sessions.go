package server

import (
	"encoding/json"
	"net/http"
	"time"

	// ← 新增
	"minibrowser/backend/internal/browser"
)

func (d Deps) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	if d.Sessions == nil {
		notImplemented(w, "创建会话")
		return
	}

	var body struct {
		ClientRequestID string           `json:"client_request_id"`
		ProjectID       string           `json:"project_id"`
		TimeoutMinutes  int              `json:"timeout_minutes"`
		StartURL        string           `json:"start_url"`
		URL             string           `json:"url"` // 兼容旧写法
		Viewport        browser.Viewport `json:"viewport"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body)
	}
	start := body.StartURL
	if start == "" {
		start = body.URL
	}

	s, err := d.Sessions.Create(r.Context(), browser.SessionOptions{
		StartURL: start,
		Viewport: body.Viewport,
	})
	if err != nil {
		writeCodeError(w, err)
		return
	}

	writeJSON(w, http.StatusAccepted, browser.CreateSessionResp{
		SessionID:   s.ID,
		Status:      s.State(), // 同步创建，直接是 running
		PollAfterMS: 0,
	})
}

func (d Deps) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeCode(w, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Sessions == nil {
		notImplemented(w, "查询会话")
		return
	}
	s, err := d.Sessions.Get(id)
	if err != nil {
		writeCodeError(w, err)
		return
	}

	st := browser.SessionStatus{
		SessionID: s.ID,
		Status:    s.State(),
		Viewport:  s.Viewport,
		TimeoutAt: s.Created.Add(browser.SessionIdleTTL).UTC().Format(time.RFC3339),
	}
	if s.State() == browser.SessionRunning {
		st.ReadyAt = s.Created.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, st)
}

func (d Deps) handleStopSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeCode(w, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Sessions == nil {
		notImplemented(w, "停止会话")
		return
	}
	if err := d.Sessions.Stop(id, "客户端请求"); err != nil {
		writeCodeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, browser.StopSessionResp{
		SessionID:    id,
		Status:       browser.SessionStopped,
		ProfileSaved: false,
		ClosedAt:     time.Now().UTC().Format(time.RFC3339),
	})
}
func (d Deps) handleObserve(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeCode(w, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Sessions == nil {
		notImplemented(w, "页面观察")
		return
	}

	var req browser.ObserveReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeCode(w, browser.ErrInvalidInput, "请求体不是合法 JSON")
		return
	}
	if err := req.Validate(); err != nil {
		// Validate 返回的是 fmt.Errorf("<code>: ...")，不是 CodeError
		writeCode(w, browser.ErrInvalidInput, err.Error())
		return
	}

	s, err := d.Sessions.Get(id)
	if err != nil {
		writeCodeError(w, err)
		return
	}
	snap, err := s.Observe(r.Context(), req.StepNo)
	if err != nil {
		writeCodeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snap)
}
func (d Deps) handleAct(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeCode(w, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Sessions == nil {
		notImplemented(w, "动作执行")
		return
	}

	var req browser.ActReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeCode(w, browser.ErrInvalidInput, "请求体不是合法 JSON")
		return
	}
	if err := req.Validate(); err != nil {
		writeCode(w, browser.ErrInvalidInput, err.Error())
		return
	}

	s, err := d.Sessions.Get(id)
	if err != nil {
		writeCodeError(w, err)
		return
	}

	resp, err := s.Act(r.Context(), req)
	if err != nil {
		writeCodeError(w, err)
		return
	}
	// 回执本身也要过契约校验：拼错了宁可 500，也别把错回执发给上层
	if err := resp.Validate(); err != nil {
		writeCodeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
