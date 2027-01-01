package server

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/evaluation"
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
	opts := browser.SessionOptions{
		StartURL:       req.StartURL,
		Viewport:       req.Viewport,
		ProfileID:      req.ProfileID,
		TimeoutMinutes: req.TimeoutMinutes,
		// ...原有字段保留
	}
	if req.ProfileID != "" {
		if d.Profiles == nil {
			notImplemented(c, "Profile")
			return
		}
		p, err := d.Profiles.Get(projectID(c), req.ProfileID)
		if err != nil {
			writeCodeError(c, err)
			return
		}
		if p.DeletedAt != "" {
			writeCode(c, browser.ErrProfileNotFound, "该 Profile 已删除")
			return
		}
		opts.ProfileID = req.ProfileID
		opts.UserDataDir = d.Profiles.Dir(req.ProfileID)
	}

	s, err := d.Sessions.Create(c.Request.Context(), req.ClientRequestID, opts)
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

	lifetime := s.MaxLifetime()
	if lifetime <= 0 {
		lifetime = browser.SessionIdleTTL
	}
	st := browser.SessionStatus{
		SessionID: s.ID,
		Status:    s.State(),
		Viewport:  s.Viewport,
		TimeoutAt: s.Created.Add(lifetime).UTC().Format(time.RFC3339),
	}
	if s.State() == browser.SessionRunning {
		st.ReadyAt = s.Created.UTC().Format(time.RFC3339)
	}
	st.PreviewURL = sessionPreviewURL(c, id)
	st.Holder = s.Holder()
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
	s, err := d.Sessions.Get(id)
	if err != nil {
		writeCodeError(c, err)
		return
	}
	if err := d.Sessions.Stop(id, "客户端请求"); err != nil {
		writeCodeError(c, err)
		return
	}
	saved := s.ProfileSaved()
	c.JSON(http.StatusOK, browser.StopSessionResp{
		SessionID:    id,
		Status:       browser.SessionStopped,
		ProfileSaved: saved,
		ClosedAt:     time.Now().UTC().Format(time.RFC3339),
	})
}

func (d Deps) archiveRecording(runID, sessionID string, rec browser.SessionRecording) {
	// 回收协程没有请求上下文，手动停止也不应因客户端断开而丢失录像。
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ref := "/api/runs/" + url.PathEscape(runID) + "/artifacts/recordings/" + sessionID + "/" + url.PathEscape(rec.File)
	if err := d.History.RegisterRecording(ctx, runID, sessionID, evaluation.Recording{
		Ref: ref, StartedAt: rec.StartedAt,
	}); err != nil {
		log.Printf("register recording %s: %v", sessionID, err)
	}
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
			req.Action.Type != browser.ActionClick && req.Action.Type != browser.ActionType &&
			req.Action.Type != browser.ActionFocusTab) {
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

// allowedOrigin 判断实时预览 WS 的 Origin 是否受信任：
//   - 没有 Origin（curl/Go/Agent/联调脚本等非浏览器客户端）→ 允许
//   - 同源（Origin 的 host == 请求的 Host）→ 允许
//   - 本机 origin（localhost / 127.0.0.1 / ::1，任意端口）→ 允许（本地前端/联调）
//   - 环境变量 MBA_ALLOWED_ORIGINS（逗号分隔）里的精确 origin → 允许
//   - 其它网页来源 → 拒绝
func allowedOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	for _, a := range strings.Split(os.Getenv("MBA_ALLOWED_ORIGINS"), ",") {
		if a = strings.TrimSpace(a); a != "" && strings.EqualFold(a, origin) {
			return true
		}
	}
	return false
}

var liveUpgrader = websocket.Upgrader{
	CheckOrigin: allowedOrigin,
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

	connID := browser.NewConnID()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		s.ReleaseConn(ctx, connID)
		cancel()
		conn.Close()
	}()

	var writeMu sync.Mutex
	writeJSON := func(v any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteJSON(v)
	}

	// 规则 1：第一条必须是 attached 文本帧
	_ = writeJSON(map[string]any{
		"type":       "attached",
		"session_id": s.ID,
		"url":        "",
		"title":      "",
		"viewport":   map[string]int{"w": s.Viewport.W, "h": s.Viewport.H, "dpr": s.Viewport.DPR},
		"seq":        1,
	})

	var seq uint32 = 0
	frames := s.SubscribeLive()
	defer s.UnsubscribeLive(frames)

	writeFrame := func(f browser.LiveFrame, repeat bool) error {
		seq++
		flags := uint16(0)
		if seq == 1 {
			flags |= 1
		}
		if repeat {
			flags |= 2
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
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteMessage(websocket.BinaryMessage, buf)
	}

	lastSent := time.Time{}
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
			mt, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			if mt != websocket.TextMessage {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			reply := s.HandleWSMessage(ctx, connID, data)
			cancel()
			if reply != nil {
				writeMu.Lock()
				_ = conn.WriteMessage(websocket.TextMessage, reply.JSON())
				writeMu.Unlock()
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
				_ = writeJSON(map[string]any{"type": "closed", "state": s.State()})
				return
			}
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
	u := "ws://" + c.Request.Host + "/api/v1/sessions/" + sessionID + "/live"
	if key := strings.TrimSpace(os.Getenv("MBA_API_KEY")); key != "" {
		u += "?token=" + url.QueryEscape(key)
	}
	return u
}
func (d Deps) bindSessionWithPreview(ctx context.Context, runID string, s *browser.Session, step int, previewURL string) error {
	if s.State() != browser.SessionRunning {
		return runs.ErrExecutionResultConflict
	}
	if err := d.History.BindSession(ctx, runID, runs.Session{
		SessionID:  s.ID,
		Status:     "ready",
		PreviewURL: previewURL,
	}, step); err != nil {
		return err
	}
	s.BindRun(runID)
	return nil
}
