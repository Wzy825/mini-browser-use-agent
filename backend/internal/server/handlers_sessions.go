package server

import (
	"encoding/json"
	"math"
	"net/http"
	"time"

	"minibrowser/backend/internal/browser"
)

func (d Deps) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	if d.Sessions == nil {
		notImplemented(w, "创建会话")
		return
	}

	var req browser.CreateSessionReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeCode(w, browser.ErrInvalidInput, "请求体不是合法 JSON")
		return
	}
	if err := req.Validate(); err != nil {
		writeCode(w, browser.ErrInvalidInput, err.Error())
		return
	}
	req = req.Normalized()
	if d.History != nil && req.RunID != "" {
		if err := d.checkSessionRun(r.Context(), req.RunID); err != nil {
			writeHistoryError(w, err)
			return
		}
	}

	s, err := d.Sessions.Create(r.Context(), req.ClientRequestID, browser.SessionOptions{
		StartURL: req.StartURL,
		Viewport: req.Viewport,
	})
	if err != nil {
		writeCodeError(w, err)
		return
	}

	if d.History != nil && req.RunID != "" {
		if err := d.bindSession(r.Context(), req.RunID, s, 0); err != nil {
			writeHistoryError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusAccepted, browser.CreateSessionResp{
		SessionID:   s.ID,
		Status:      s.State(), // 仍是 running，等罗权确认后再议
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
	if d.History != nil {
		if req.StepNo > math.MaxInt32 {
			writeCode(w, browser.ErrInvalidInput, "步号超出范围")
			return
		}
		if err := d.bindSession(r.Context(), req.RunID, s, req.StepNo); err != nil {
			writeHistoryError(w, err)
			return
		}
	}

	snap, err := s.Observe(r.Context(), req.StepNo)
	if d.History != nil {
		if saveErr := d.recordObservation(r.Context(), id, req, snap, err); saveErr != nil {
			writeHistoryError(w, saveErr)
			return
		}
	}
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

	if d.History != nil {
		if req.StepNo > math.MaxInt32 || (req.Action.Type != browser.ActionOpen && req.Action.Type != browser.ActionClick) {
			writeCode(w, browser.ErrInvalidInput, "步号超出范围或动作暂不支持")
			return
		}
		if err := d.bindSession(r.Context(), req.RunID, s, req.StepNo); err != nil {
			writeHistoryError(w, err)
			return
		}
	}
	resp, err := s.Act(r.Context(), req)
	if err != nil {
		writeCodeError(w, err)
		return
	}
	if d.History != nil {
		if err := d.recordAction(r.Context(), id, req, resp, time.Now().UTC()); err != nil {
			writeHistoryError(w, err)
			return
		}
	} else if err := resp.Validate(); err != nil {
		writeCodeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}
