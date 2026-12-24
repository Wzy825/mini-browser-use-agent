package server

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"time"

	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/runs"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func (d Deps) handleCreateSession(c *gin.Context) {
	if d.Sessions == nil {
		notImplemented(c, "创建会话")
		return
	}

	var req browser.CreateSessionReq
	if err := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)).Decode(&req); err != nil {
		writeCode(c, browser.ErrInvalidInput, "请求体不是合法 JSON")
		return
	}
	if err := req.Validate(); err != nil {
		writeCode(c, browser.ErrInvalidInput, err.Error())
		return
	}
	req = req.Normalized()
	if d.History != nil && req.RunID != "" {
		if err := d.checkSessionRun(c.Request.Context(), req.RunID); err != nil {
			writeHistoryError(c.Writer, err)
			return
		}
	}

	s, err := d.Sessions.Create(c.Request.Context(), req.ClientRequestID, browser.SessionOptions{
		StartURL: req.StartURL,
		Viewport: req.Viewport,
	})
	if err != nil {
		writeCodeError(c, err)
		return
	}

	if d.History != nil && req.RunID != "" {
		if err := d.bindSessionWithPreview(c.Request.Context(), req.RunID, s, 0, sessionPreviewURL(c, s.ID)); err != nil {
			writeHistoryError(c.Writer, err)
			return
		}
	}
	c.JSON(http.StatusAccepted, browser.CreateSessionResp{
		SessionID:   s.ID,
		Status:      s.State(),
		PollAfterMS: 0,
	})
}
func (d Deps) handleGetSession(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		writeCode(c, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Sessions == nil {
		notImplemented(c, "查询会话")
		return
	}
	s, err := d.Sessions.Get(id)
	if err != nil {
		writeCodeError(c, err)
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
	st.PreviewURL = sessionPreviewURL(c, id)
	c.JSON(http.StatusOK, st)
}

func (d Deps) handleStopSession(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		writeCode(c, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Sessions == nil {
		notImplemented(c, "停止会话")
		return
	}
	if err := d.Sessions.Stop(id, "客户端请求"); err != nil {
		writeCodeError(c, err)
		return
	}
	c.JSON(http.StatusOK, browser.StopSessionResp{
		SessionID:    id,
		Status:       browser.SessionStopped,
		ProfileSaved: false,
		ClosedAt:     time.Now().UTC().Format(time.RFC3339),
	})
}
func (d Deps) handleObserve(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		writeCode(c, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Sessions == nil {
		notImplemented(c, "页面观察")
		return
	}

	var req browser.ObserveReq
	if err := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)).Decode(&req); err != nil {
		writeCode(c, browser.ErrInvalidInput, "请求体不是合法 JSON")
		return
	}
	if err := req.Validate(); err != nil {
		writeCode(c, browser.ErrInvalidInput, err.Error())
		return
	}

	s, err := d.Sessions.Get(id)
	if err != nil {
		writeCodeError(c, err)
		return
	}
	if d.History != nil {
		if req.StepNo > math.MaxInt32 {
			writeCode(c, browser.ErrInvalidInput, "步号超出范围")
			return
		}
		if err := d.bindSessionWithPreview(c.Request.Context(), req.RunID, s, req.StepNo, sessionPreviewURL(c, s.ID)); err != nil {
			writeHistoryError(c.Writer, err)
			return
		}
	}

	snap, err := s.Observe(c.Request.Context(), req.StepNo)
	if d.History != nil {
		if saveErr := d.recordObservation(c.Request.Context(), id, req, snap, err); saveErr != nil {
			writeHistoryError(c.Writer, saveErr)
			return
		}
		if d.CaptureFailures && (err != nil || snap.Error != nil) {
			d.captureFailure(c.Request.Context(), s, req.RunID, req.StepNo)
		}
	}
	if err != nil {
		writeCodeError(c, err)
		return
	}
	c.JSON(http.StatusOK, snap)
}
func (d Deps) handleAct(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		writeCode(c, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Sessions == nil {
		notImplemented(c, "动作执行")
		return
	}

	var req browser.ActReq
	if err := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)).Decode(&req); err != nil {
		writeCode(c, browser.ErrInvalidInput, "请求体不是合法 JSON")
		return
	}
	if err := req.Validate(); err != nil {
		writeCode(c, browser.ErrInvalidInput, err.Error())
		return
	}

	s, err := d.Sessions.Get(id)
	if err != nil {
		writeCodeError(c, err)
		return
	}

	if d.History != nil {
		if req.StepNo > math.MaxInt32 || (req.Action.Type != browser.ActionOpen &&
			req.Action.Type != browser.ActionClick && req.Action.Type != browser.ActionType) {
			writeCode(c, browser.ErrInvalidInput, "步号超出范围或动作暂不支持")
			return
		}
		if err := d.bindSessionWithPreview(c.Request.Context(), req.RunID, s, req.StepNo, sessionPreviewURL(c, s.ID)); err != nil {
			writeHistoryError(c.Writer, err)
			return
		}
	}
	resp, err := s.Act(c.Request.Context(), req)
	if err != nil {
		writeCodeError(c, err)
		return
	}
	if d.History != nil {
		if err := d.recordAction(c.Request.Context(), id, req, resp, time.Now().UTC()); err != nil {
			writeHistoryError(c.Writer, err)
			return
		}
		if d.CaptureFailures && resp.Status == browser.ActFailed && !hasScreenshot(resp.Artifacts) {
			d.captureFailure(c.Request.Context(), s, req.RunID, req.StepNo)
		}
	} else if err := resp.Validate(); err != nil {
		writeCodeError(c, err)
		return
	}
	c.JSON(http.StatusOK, resp)
}

var liveUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true }, // MVP：联调放开
}

func (d Deps) handleLive(c *gin.Context) {
	id := c.Param("id")
	if id == "" {
		writeCode(c, browser.ErrInvalidInput, "会话编号不能为空")
		return
	}
	if d.Sessions == nil {
		notImplemented(c, "实时预览")
		return
	}
	s, err := d.Sessions.Get(id)
	if err != nil {
		writeCodeError(c, err)
		return
	}

	conn, err := liveUpgrader.Upgrade(c.Writer, c.Request, nil)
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

	writeFrame := func(f browser.LiveFrame, repeat bool) error {
		seq++
		flags := uint16(0)
		if seq == 1 {
			flags |= 1 // 首帧必须是关键帧
		}
		if repeat {
			flags |= 2 // FlagRepeat：保活重发
		}
		buf := make([]byte, 16+len(f.JPG))
		buf[0] = 'F'
		buf[1] = 1
		binary.BigEndian.PutUint16(buf[2:4], flags)
		binary.BigEndian.PutUint32(buf[4:8], seq)
		ts := f.Captured
		if ts.IsZero() {
			ts = time.Now()
		}
		binary.BigEndian.PutUint64(buf[8:16], uint64(ts.UnixMilli()))
		copy(buf[16:], f.JPG)
		return conn.WriteMessage(websocket.BinaryMessage, buf)
	}

	lastSent := time.Time{}

	// 首帧补发：连上时已经有帧就立刻发，静态页面可能不会再出新帧
	if f, ok := s.LastFrame(); ok {
		if err := writeFrame(f, false); err != nil {
			return
		}
		lastSent = time.Now()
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
		case f := <-frames:
			if err := writeFrame(f, false); err != nil {
				return
			}
			lastSent = time.Now()
		case <-tk.C:
			s.Touch()
			if s.State() != browser.SessionRunning {
				_ = conn.WriteJSON(map[string]any{"type": "closed", "state": s.State()})
				return
			}
			// 保活：1 秒没发过帧就重发最近一帧（FlagRepeat）
			if time.Since(lastSent) >= time.Second {
				if f, ok := s.LastFrame(); ok {
					if err := writeFrame(f, true); err != nil {
						return
					}
					lastSent = time.Now()
				}
			}
		}
	}
}

func sessionPreviewURL(c *gin.Context, sessionID string) string {
	return "ws://" + c.Request.Host + "/api/v1/sessions/" + sessionID + "/live"
}
func (d Deps) bindSessionWithPreview(ctx context.Context, runID string, s *browser.Session, step int, previewURL string) error {
	if s.State() != browser.SessionRunning {
		return runs.ErrExecutionResultConflict
	}
	return d.History.BindSession(ctx, runID, runs.Session{
		SessionID:  s.ID,
		Status:     "ready",
		PreviewURL: previewURL,
	}, step)
}
