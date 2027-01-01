package browser

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"sort"
	"sync"
	"time"

	"minibrowser/backend/internal/browser/cdp"
)

const (
	SessionIdleTTL     = 120 * time.Second // 硬上限：这么久没任何操作就回收
	SessionStartBudget = 20 * time.Second  // 建会话预算（P95 ≤20s）
	SessionStopBudget  = 1 * time.Second   // 等浏览器退出的上限
)

// Session 一台会话 = 一个浏览器进程 + 一条 CDP 连接 + 一个首屏。
type Session struct {
	ID       string
	Created  time.Time
	Viewport Viewport

	mu          sync.RWMutex
	state       string // running / starting / stopped / failed（常量在 contract.go）
	reason      string // failed / stopped 的原因
	lastTouch   time.Time
	maxLifetime time.Duration // 会话硬上限（来自 timeout_minutes）；0=不设
	chrome      *Chrome
	cdp         *cdp.Client
	pageID      string // 当前 active tab 的 targetId
	pageSID     string // 当前 active tab 的 CDP sessionId
	tabs        *tabState
	tabSIDs     map[string]string // targetID → CDP sessionId（受 mu 保护）

	stopOnce  sync.Once
	obsMu     sync.Mutex
	elemByID  map[string]int  // 当前这批编号 → backendNodeId
	elemSeq   int             // 会话内单调编号，跨 observe 不复用
	knownIDs  map[string]bool // 历史发过的编号：不在当前表里但出现过 → stale
	elemAt    time.Time       // 最近一次 observe 时间（stale_after_ms 用）
	liveMu    sync.Mutex
	liveSubs  map[chan LiveFrame]struct{}
	lastFrame *LiveFrame
	// 人工接管：控制权租约 + 输入串行 + 每个 ws 连接的按键/鼠标状态
	inputMu        sync.Mutex
	lease          Lease
	pressedKeys    map[string]map[string]bool // connID → keyID → 按下
	pressedButtons map[string]map[string]bool // connID → button → 按下
	lastPos        map[string][2]float64      // connID → 最后鼠标位置（CSS px）
	// 导航归因（Network 事件写入，受 mu 保护）
	netStatus     int
	netErrText    string
	mainRequestID string // 当前导航的主文档 requestId：子帧请求一律忽略
	mainFrameID   string // 当前 active tab 的主帧 frameId（切 tab 时更新）
	// Profile
	profileID    string
	profileSaved bool
	userDataDir  string
	visitedSites map[string]bool
	// 产物 / 录像
	runID      string
	sharedRuns bool            // 切换过运行的会话不能把整段录像归给任一运行
	downloads  downloadTracker // 受 mu 保护
	recMu      sync.Mutex
	recStart   time.Time
	recFrames  [][]byte
	recStop    chan struct{}
	recDone    chan struct{}
	recResult  *SessionRecording
}
type SessionOptions struct {
	Viewport       Viewport
	StartURL       string
	Headful        bool
	UserDataDir    string
	ProfileID      string
	TimeoutMinutes int // 会话最长存活（分钟）
}

// NewSession 建会话：起浏览器 → 连 CDP → 拿首屏 → 定视口。
// 任何一步失败都必须把已起的进程收掉，不能留孤儿。
func NewSession(ctx context.Context, opts SessionOptions) (*Session, error) {
	s := &Session{
		ID:        newSessionID(),
		Created:   time.Now(),
		state:     SessionStarting,
		lastTouch: time.Now(),
		Viewport:  opts.Viewport.WithDefaults(),
	}
	s.profileID = opts.ProfileID
	s.userDataDir = opts.UserDataDir
	if opts.TimeoutMinutes > 0 {
		s.maxLifetime = time.Duration(opts.TimeoutMinutes) * time.Minute
	}
	startCtx, cancel := context.WithTimeout(ctx, SessionStartBudget)
	defer cancel()

	// ① 起浏览器
	ch, err := LaunchChrome(startCtx, ChromeOptions{
		UserDataDir: opts.UserDataDir,
		Headful:     opts.Headful,
		StartURL:    opts.StartURL,
	})
	if err != nil {
		s.fail(ErrSessionNotReady, "启动浏览器失败: "+err.Error())
		return nil, NewCodeError(ErrSessionNotReady, s.Reason())
	}

	// ② 连 CDP
	c, err := ConnectCDP(startCtx, ch.WSURL())
	if err != nil {
		_ = ch.Close()
		s.fail(ErrSessionNotReady, "连接浏览器失败: "+err.Error())
		return nil, err
	}
	s.chrome, s.cdp = ch, c

	// ③ 拿首屏
	pageID, pageSID, err := firstPage(startCtx, c)
	if err != nil || pageSID == "" {
		s.Stop("初始化首屏失败")
		s.fail(ErrSessionNotReady, "初始化首屏失败")
		return nil, NewCodeError(ErrSessionNotReady, "初始化首屏失败")
	}
	s.pageID, s.pageSID = pageID, pageSID
	s.tabs = newTabState()
	s.tabSIDs = map[string]string{pageID: pageSID}
	_, _ = s.tabs.Upsert(pageID, "", "", "", false, time.Now())
	// 主帧 id：Network 事件只认"当前导航的主文档"请求
	var ft struct {
		FrameTree struct {
			Frame struct {
				ID string `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	mainFrameID := ""
	if err := c.Call(startCtx, pageSID, "Page.getFrameTree", nil, &ft); err == nil {
		mainFrameID = ft.FrameTree.Frame.ID
	}
	s.mu.Lock()
	s.mainFrameID = mainFrameID
	s.mu.Unlock()
	if err := s.setupDownloads(startCtx); err != nil {
		s.Stop("初始化下载目录失败")
		s.fail(ErrSessionNotReady, "初始化下载目录失败: "+err.Error())
		return nil, NewCodeError(ErrSessionNotReady, "初始化下载目录失败: "+err.Error())
	}

	// 网络事件：导航失败/状态码归因（仅主文档请求，子帧 403 不算）
	_ = c.Call(startCtx, pageSID, "Network.enable", nil, nil)
	c.On("Network.requestWillBeSent", func(sid string, params json.RawMessage) {
		if sid != s.PageSession() {
			return
		}
		var p struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			FrameID   string `json:"frameId"`
		}
		if json.Unmarshal(params, &p) != nil {
			return
		}
		if p.Type != "Document" || p.FrameID == "" || p.FrameID != s.ActiveFrameID() {
			return
		}
		s.mu.Lock()
		s.mainRequestID = p.RequestID
		s.netStatus = 0
		s.netErrText = ""
		s.mu.Unlock()
	})
	c.On("Network.responseReceived", func(sid string, params json.RawMessage) {
		if sid != s.PageSession() {
			return
		}
		var p struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			Response  struct {
				Status int `json:"status"`
			} `json:"response"`
		}
		if json.Unmarshal(params, &p) != nil || p.Type != "Document" {
			return
		}
		s.mu.Lock()
		if p.RequestID == s.mainRequestID {
			s.netStatus = p.Response.Status
		}
		s.mu.Unlock()
	})
	c.On("Network.loadingFailed", func(sid string, params json.RawMessage) {
		if sid != s.PageSession() {
			return
		}
		var p struct {
			RequestID string `json:"requestId"`
			Type      string `json:"type"`
			ErrorText string `json:"errorText"`
		}
		if json.Unmarshal(params, &p) != nil || p.Type != "Document" {
			return
		}
		s.mu.Lock()
		if p.RequestID == s.mainRequestID {
			s.netErrText = p.ErrorText
		}
		s.mu.Unlock()
	})
	// ④ 定视口（坐标基准，必须建会话时就定死）
	if err := SetViewport(startCtx, c, pageSID, s.Viewport); err != nil {
		s.Stop("设置视口失败")
		s.fail(ErrSessionNotReady, "设置视口失败: "+err.Error())
		return nil, NewCodeError(ErrSessionNotReady, "设置视口失败: "+err.Error())
	}
	// 起始网址用 CDP 导航，不走命令行参数（防止被当成 Chrome 开关）
	if opts.StartURL != "" {
		_ = c.Call(startCtx, pageSID, "Page.enable", nil, nil)
		if err := c.Call(startCtx, pageSID, "Page.navigate",
			map[string]any{"url": opts.StartURL}, nil); err != nil {
			s.Stop("打开起始网址失败")
			s.fail(ErrSessionNotReady, "打开起始网址失败: "+err.Error())
			return nil, NewCodeError(ErrSessionNotReady, "打开起始网址失败: "+err.Error())
		}
		// 等页面加载完（最多 10 秒）
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			var r struct {
				Result struct {
					Value string `json:"value"`
				} `json:"result"`
			}
			if err := c.Call(startCtx, pageSID, "Runtime.evaluate", map[string]any{
				"expression": "document.readyState", "returnByValue": true,
			}, &r); err == nil && r.Result.Value == "complete" {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	// 实时画面：Page 域要先 enable；收到帧 → 入队广播 → 再 ack（不 ack 只推第一帧）
	_ = c.Call(startCtx, pageSID, "Page.enable", nil, nil)
	c.On("Page.screencastFrame", func(sid string, params json.RawMessage) {
		if sid != s.PageSession() {
			return
		}
		var f struct {
			Data      string `json:"data"`
			SessionID int    `json:"sessionId"` // 帧序号，不是 CDP 会话号
		}
		if json.Unmarshal(params, &f) != nil {
			return
		}
		captured := time.Now()
		jpg, err := base64.StdEncoding.DecodeString(f.Data)
		if err == nil {
			s.broadcastFrame(jpg, captured)
		}
		// 无论帧有没有被丢掉都要 ack，否则浏览器只推第一帧
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = c.Call(ctx, sid, "Page.screencastFrameAck",
				map[string]any{"sessionId": f.SessionID}, nil)
		}()
	})
	_ = c.Call(startCtx, pageSID, "Page.startScreencast", map[string]any{
		"format": "jpeg", "quality": 70,
		"maxWidth": 1440, "maxHeight": 900,
		"everyNthFrame": 1,
	}, nil)
	s.mu.Lock()
	s.state = SessionRunning
	s.lastTouch = time.Now()
	s.mu.Unlock()
	s.startRecording()
	// 多 tab：发现/关闭/更新
	_ = c.Call(startCtx, "", "Target.setDiscoverTargets", map[string]any{"discover": true}, nil)
	c.On("Target.targetCreated", func(_ string, p json.RawMessage) { s.onTargetCreated(p) })
	c.On("Target.targetDestroyed", func(_ string, p json.RawMessage) { s.onTargetDestroyed(p) })
	c.On("Target.targetInfoChanged", func(_ string, p json.RawMessage) { s.onTargetInfoChanged(p) })
	return s, nil
}

// Stop 停会话，幂等：调多少次都只真正执行一次。
//
// 顺序很关键：先 Browser.close 让浏览器自己落盘（cookie / localStorage），
// 再等进程退出，超时才 kill，最后关 CDP。
func (s *Session) Stop(reason string) {
	s.stopOnce.Do(func() {
		// ① 停止抓帧；录像编码丢后台，与关浏览器并行
		var encDone <-chan struct{}
		if frames, started, ok := s.takeRecording(); ok {
			encDone = s.encodeRecordingAsync(frames, started)
		}
		// ② 关浏览器（等待缩短）
		if s.cdp != nil {
			ctx, cancel := context.WithTimeout(context.Background(), SessionStopBudget)
			_ = s.cdp.Call(ctx, "", "Browser.close", nil, nil)
			cancel()
		}
		if s.chrome != nil {
			if !s.chrome.WaitExit(1 * time.Second) {
				_ = s.chrome.Close()
			}
		}
		if s.cdp != nil {
			s.cdp.Close()
		}
		// ③ 等录像编码完成（与①②重叠，保证登记时已有结果）
		if encDone != nil {
			<-encDone
		}
		s.cleanupDownloads()
		s.mu.Lock()
		s.state = SessionStopped
		s.reason = reason
		if s.profileID != "" && s.chrome != nil && profileDirHasData(s.userDataDir) {
			s.profileSaved = true
		}
		s.mu.Unlock()
	})
}
func (s *Session) ProfileID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.profileID
}

func (s *Session) ProfileSaved() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.profileSaved
}

func (s *Session) noteURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return
	}
	s.mu.Lock()
	if s.visitedSites == nil {
		s.visitedSites = map[string]bool{}
	}
	s.visitedSites[u.Hostname()] = true
	s.mu.Unlock()
}

func (s *Session) Sites() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.visitedSites))
	for h := range s.visitedSites {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// Touch 每次有效操作调一次，用来续命（空闲超时靠它）。
func (s *Session) Touch() {
	s.mu.Lock()
	s.lastTouch = time.Now()
	s.mu.Unlock()
}

func (s *Session) State() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.state
}

func (s *Session) Reason() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.reason
}

// CaptureScreenshot 直接截取当前视口，避免复用导航前的实时预览帧。
func (s *Session) CaptureScreenshot(ctx context.Context) ([]byte, error) {
	var result struct {
		Data []byte `json:"data"`
	}
	err := s.cdp.Call(ctx, s.pageSID, "Page.captureScreenshot", map[string]any{
		"format": "jpeg", "quality": 80, "captureBeyondViewport": false,
	}, &result)
	return result.Data, err
}

// BindRun 记住这台会话服务的 run（产物/录像归属用）。
func (s *Session) BindRun(runID string) {
	s.mu.Lock()
	if s.runID != "" && s.runID != runID {
		s.sharedRuns = true
	}
	s.runID = runID
	s.mu.Unlock()
}

func (s *Session) recordingOwner() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.sharedRuns {
		return ""
	}
	return s.runID
}
func (s *Session) RunID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.runID
}

func (s *Session) PageSession() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pageSID
}

// ActiveFrameID 返回当前 active tab 的主帧 frameId（切 tab 时更新，受 mu 保护）。
func (s *Session) ActiveFrameID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.mainFrameID
}
func (s *Session) MaxLifetime() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.maxLifetime
}
func (s *Session) PageTarget() string { return s.pageID }
func (s *Session) CDP() *cdp.Client   { return s.cdp }

func (s *Session) IdleFor() time.Duration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return time.Since(s.lastTouch)
}

func (s *Session) fail(code, msg string) {
	s.mu.Lock()
	s.state = SessionFailed
	s.reason = code + ": " + msg
	s.mu.Unlock()
}

// firstPage 拿第一个 page target 并 attach（扁平模式）。
func firstPage(ctx context.Context, c *cdp.Client) (targetID, sessionID string, err error) {
	var ts struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			URL      string `json:"url"`
		} `json:"targetInfos"`
	}
	if err = c.Call(ctx, "", "Target.getTargets", nil, &ts); err != nil {
		return "", "", err
	}

	// 优先 about:blank，避开 Edge 的 sync-confirmation 弹窗
	for _, t := range ts.TargetInfos {
		if t.Type != "page" {
			continue
		}
		if t.URL == "about:blank" {
			targetID = t.TargetID
			break
		}
		if targetID == "" {
			targetID = t.TargetID
		}
	}
	if targetID == "" {
		return "", "", nil
	}

	var att struct {
		SessionID string `json:"sessionId"`
	}
	if err = c.Call(ctx, "", "Target.attachToTarget",
		map[string]any{"targetId": targetID, "flatten": true}, &att); err != nil {
		return "", "", err
	}
	return targetID, att.SessionID, nil
}

func newSessionID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "ses_" + hex.EncodeToString(b[:])
}
