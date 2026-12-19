package server

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"time"

	"minibrowser/backend/internal/browser"

	"github.com/gorilla/websocket"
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
	st.PreviewURL = "ws://" + r.Host + "/api/v1/sessions/" + id + "/live"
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

var liveUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true }, // MVP：联调放开
}

func (d Deps) handleLive(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeCode(w, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Sessions == nil {
		notImplemented(w, "实时预览")
		return
	}
	s, err := d.Sessions.Get(id)
	if err != nil {
		writeCodeError(w, err)
		return
	}

	conn, err := liveUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	defer conn.Close()
	// 规则 1：第一条必须是 attached 文本帧（前端按 session_id 匹配）
	_ = conn.WriteJSON(map[string]any{
		"type":       "attached",
		"session_id": s.ID,
		"url":        "",
		"title":      "",
		"viewport":   map[string]int{"w": 1440, "h": 900, "dpr": 1},
		"seq":        1,
	})

	var seq uint32 = 0
	frames := s.SubscribeLive()
	defer s.UnsubscribeLive(frames)

	writeFrame := func(jpg []byte) error {
		seq++
		flags := uint16(0)
		if seq == 1 {
			flags |= 1 // 第一帧必须是关键帧
		}
		buf := make([]byte, 16+len(jpg))
		buf[0] = 'F'
		buf[1] = 1
		binary.BigEndian.PutUint16(buf[2:4], flags)
		binary.BigEndian.PutUint32(buf[4:8], seq)
		binary.BigEndian.PutUint64(buf[8:16], uint64(time.Now().UnixMilli()))
		copy(buf[16:], jpg)
		return conn.WriteMessage(websocket.BinaryMessage, buf)
	}

	// 首帧补发：连上时已经有帧就立刻发，静态页面可能不会再出新帧
	if jpg := s.LastFrame(); len(jpg) > 0 {
		if err := writeFrame(jpg); err != nil {
			return
		}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	tk := time.NewTicker(500 * time.Millisecond)
	defer tk.Stop()

	for {
		select {
		case <-done:
			return
		case jpg := <-frames:
			seq++
			flags := uint16(0)
			if seq == 1 {
				flags |= 1 // 第一帧必须是关键帧
			}
			buf := make([]byte, 16+len(jpg))
			buf[0] = 'F' // FrameMagic
			buf[1] = 1   // FrameVersion
			binary.BigEndian.PutUint16(buf[2:4], flags)
			binary.BigEndian.PutUint32(buf[4:8], seq)
			binary.BigEndian.PutUint64(buf[8:16], uint64(time.Now().UnixMilli()))
			copy(buf[16:], jpg)
			if err := conn.WriteMessage(websocket.BinaryMessage, buf); err != nil {
				return
			}
		case <-tk.C:
			s.Touch()
			if s.State() != browser.SessionRunning {
				_ = conn.WriteJSON(map[string]any{"type": "closed", "state": s.State()})
				return
			}
		}
	}
}
