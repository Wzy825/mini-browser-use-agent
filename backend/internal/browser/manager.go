package browser

import (
	"context"
	"sync"
	"time"
)

// ProfileMark 会话停掉时通知 Profile 记录“最近使用”（由 FileProfileStore 实现）。
type ProfileMark interface {
	MarkUsed(profileID string, now time.Time, sites []string)
}

// RunStateFunc 查询 Run 当前状态；waitReason 为 Run.WaitReason（blocked 时可能是 human/approval），
// found=false 表示库里查不到。
type RunStateFunc func(ctx context.Context, runID string) (status, waitReason string, found bool)

// Manager 会话注册表。并发安全；负责建、查、停、列表和空闲回收。
type Manager struct {
	mu            sync.Mutex
	sessions      map[string]*Session
	byKey         map[string]*Session     // client_request_id → 会话（幂等复用）
	inflight      map[string]*inflightReq // 正在创建的同键请求
	profileUse    map[string]string       // profileID → 占用的会话/创建键
	profileMark   ProfileMark             // 停会话后记 Profile 使用
	lookupRun     RunStateFunc            // run 状态查询（为空时退回纯空闲回收）
	saveRecording func(runID, sessionID string, rec SessionRecording)
	closed        bool

	ttl     time.Duration
	gcEvery time.Duration
	stopGC  context.CancelFunc
	gcDone  chan struct{}
}

type inflightReq struct {
	done chan struct{}
	sess *Session
	err  error
}

func NewManager(ttl time.Duration) *Manager {
	if ttl <= 0 {
		ttl = SessionIdleTTL
	}
	return &Manager{
		sessions:   map[string]*Session{},
		byKey:      map[string]*Session{},
		inflight:   map[string]*inflightReq{},
		profileUse: map[string]string{},
		ttl:        ttl,
		gcEvery:    10 * time.Second,
	}
}

// SetProfileMark 注入 Profile 使用记录器（FileProfileStore）。
func (m *Manager) SetProfileMark(pm ProfileMark) {
	m.mu.Lock()
	m.profileMark = pm
	m.mu.Unlock()
}

// SetRunLookup 注入 run 状态查询：绑定了 run 的会话按 run 状态决定是否回收。
func (m *Manager) SetRunLookup(fn RunStateFunc) {
	m.mu.Lock()
	m.lookupRun = fn
	m.mu.Unlock()
}

// SetRecordingSink 在会话停止并完成编码后同步登记归属明确的录像。
func (m *Manager) SetRecordingSink(fn func(runID, sessionID string, rec SessionRecording)) {
	m.mu.Lock()
	m.saveRecording = fn
	m.mu.Unlock()
}

// Start 起回收协程。用完调 Close 停掉。
func (m *Manager) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	m.stopGC = cancel
	m.gcDone = make(chan struct{})
	go m.gcLoop(ctx)
}

// Close 停掉回收协程并收掉所有会话。
func (m *Manager) Close() {
	if m.stopGC != nil {
		m.stopGC()
		<-m.gcDone
	}

	m.mu.Lock()
	m.closed = true
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.sessions = map[string]*Session{}
	m.profileUse = map[string]string{}
	m.byKey = map[string]*Session{}
	m.inflight = map[string]*inflightReq{}
	m.mu.Unlock()

	for _, s := range list {
		m.finishSession(s, "服务关闭")
	}
}

func (m *Manager) Create(ctx context.Context, key string, opts SessionOptions) (*Session, error) {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, NewCodeError(ErrSessionNotReady, "服务正在关闭")
	}
	if s, ok := m.byKey[key]; ok {
		m.mu.Unlock()
		return s, nil
	}
	if inf, ok := m.inflight[key]; ok {
		m.mu.Unlock()
		<-inf.done
		return inf.sess, inf.err
	}
	// 同一个 Profile 不能同时开两个会话（Chrome 单例锁）
	if opts.ProfileID != "" {
		if _, busy := m.profileUse[opts.ProfileID]; busy {
			m.mu.Unlock()
			return nil, NewCodeError(ErrProfileInUse, "Profile 正在被其它会话使用: "+opts.ProfileID)
		}
		m.profileUse[opts.ProfileID] = key
	}
	inf := &inflightReq{done: make(chan struct{})}
	m.inflight[key] = inf
	m.mu.Unlock()

	s, err := NewSession(ctx, opts)

	m.mu.Lock()
	delete(m.inflight, key)
	var toStop *Session
	if err == nil {
		if m.closed {
			toStop = s
			s = nil
			err = NewCodeError(ErrSessionNotReady, "服务正在关闭")
			if opts.ProfileID != "" {
				delete(m.profileUse, opts.ProfileID)
			}
		} else {
			m.sessions[s.ID] = s
			m.byKey[key] = s
			if opts.ProfileID != "" {
				m.profileUse[opts.ProfileID] = s.ID
			}
		}
	} else if opts.ProfileID != "" {
		delete(m.profileUse, opts.ProfileID)
	}
	inf.sess, inf.err = s, err
	m.mu.Unlock()

	if toStop != nil {
		toStop.Stop("服务已关闭")
	}
	close(inf.done)
	return s, err
}

func (m *Manager) Stop(id, reason string) error {
	m.mu.Lock()
	s, ok := m.sessions[id]
	if ok {
		delete(m.sessions, id)
		for k, v := range m.byKey {
			if v == s {
				delete(m.byKey, k)
			}
		}
		if pid := s.ProfileID(); pid != "" && m.profileUse[pid] == s.ID {
			delete(m.profileUse, pid)
		}
	}
	m.mu.Unlock()
	if !ok {
		return NewCodeError(ErrSessionNotFound, "会话不存在: "+id)
	}
	m.finishSession(s, reason)
	return nil
}

// 手动停止、超时回收和服务关闭共用同一条收尾路径，编码、归档均在管理器锁外执行。
func (m *Manager) finishSession(s *Session, reason string) {
	s.Stop(reason)
	m.mu.Lock()
	pm, save := m.profileMark, m.saveRecording
	m.mu.Unlock()
	if pid := s.ProfileID(); pm != nil && pid != "" && s.ProfileSaved() {
		pm.MarkUsed(pid, time.Now().UTC(), s.Sites())
	}
	if runID := s.recordingOwner(); save != nil && runID != "" {
		if rec, ok := s.Recording(); ok {
			save(runID, s.ID, rec)
		}
	}
}

// ProfileInUse 有没有会话正在使用这个 Profile。
func (m *Manager) ProfileInUse(profileID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.profileUse[profileID]
	return ok
}

// Get 查一台会话。不存在返回 session_not_found。
func (m *Manager) Get(id string) (*Session, error) {
	m.mu.Lock()
	s, ok := m.sessions[id]
	m.mu.Unlock()
	if !ok {
		return nil, NewCodeError(ErrSessionNotFound, "会话不存在: "+id)
	}
	return s, nil
}

// SessionView 对外暴露的会话视图（不含 CDP 句柄）。
type SessionView struct {
	ID        string    `json:"id"`
	State     string    `json:"state"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	IdleFor   int64     `json:"idle_seconds"`
	Viewport  Viewport  `json:"viewport"`
}

func (m *Manager) List() []SessionView {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]SessionView, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, viewOf(s))
	}
	return out
}

func (m *Manager) View(id string) (SessionView, error) {
	s, err := m.Get(id)
	if err != nil {
		return SessionView{}, err
	}
	return viewOf(s), nil
}

func viewOf(s *Session) SessionView {
	return SessionView{
		ID:        s.ID,
		State:     s.State(),
		Reason:    s.Reason(),
		CreatedAt: s.Created,
		IdleFor:   int64(s.IdleFor().Seconds()),
		Viewport:  s.Viewport,
	}
}

// gcLoop 每 10 秒扫一次，把空闲超过 ttl 的会话收掉。
func (m *Manager) gcLoop(ctx context.Context) {
	defer close(m.gcDone)
	tk := time.NewTicker(m.gcEvery)
	defer tk.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
			m.sweep()
		}
	}
}

func (m *Manager) sweep() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	m.mu.Lock()
	lookup := m.lookupRun
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.mu.Unlock()

	var toStop []*Session
	var stopReasons []string

	for _, s := range list {
		if s.State() != SessionRunning {
			continue
		}

		reason := ""
		switch {
		case s.MaxLifetime() > 0 && time.Since(s.Created) > s.MaxLifetime():
			// ① 硬上限 timeout_minutes
			reason = "超过会话最长存活时间"

		case s.RunID() != "" && lookup != nil:
			// ② 绑定了 run：按 run 状态决定，不按空闲回收
			status, wait, found := lookup(ctx, s.RunID())
			switch {
			case !found:
				if s.IdleFor() > m.ttl {
					reason = "空闲超时"
				}
			case status == "pending" || status == "running" || status == "paused":
				s.Touch() // run 还活着 → 保活
			case status == "blocked" && wait != "":
				s.Touch() // 等待人工/审批（活跃等待）→ 保活
			default:
				reason = "任务已结束(" + status + ")"
			}
		case s.IdleFor() > m.ttl:
			// ③ 没绑 run（或没注入查询）→ 空闲回收
			reason = "空闲超时"
		}

		if reason != "" {
			toStop = append(toStop, s)
			stopReasons = append(stopReasons, reason)
		}
	}

	if len(toStop) == 0 {
		return
	}

	m.mu.Lock()
	var dead []*Session
	var reasons []string
	for i, s := range toStop {
		cur, ok := m.sessions[s.ID]
		if !ok || cur != s {
			continue
		}
		delete(m.sessions, s.ID)
		for k, v := range m.byKey {
			if v == s {
				delete(m.byKey, k)
			}
		}
		if pid := s.ProfileID(); pid != "" {
			delete(m.profileUse, pid)
		}
		dead = append(dead, s)
		reasons = append(reasons, stopReasons[i])
	}
	m.mu.Unlock()

	for i, s := range dead {
		m.finishSession(s, reasons[i])
	}
}
