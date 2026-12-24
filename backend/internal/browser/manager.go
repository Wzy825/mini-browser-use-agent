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

// Manager 会话注册表。并发安全；负责建、查、停、列表和空闲回收。
type Manager struct {
	mu          sync.Mutex
	sessions    map[string]*Session
	byKey       map[string]*Session     // client_request_id → 会话（幂等复用）
	inflight    map[string]*inflightReq // 正在创建的同键请求
	profileUse  map[string]string       // profileID → 占用的会话/创建键
	profileMark ProfileMark             // 停会话后记 Profile 使用
	closed      bool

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
		s.Stop("服务关闭")
		m.markProfileUsed(s)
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
	s.Stop(reason)
	m.markProfileUsed(s)
	return nil
}

// markProfileUsed 会话停掉后记一次 Profile 使用（只在确实落盘时记）。
func (m *Manager) markProfileUsed(s *Session) {
	m.mu.Lock()
	pm := m.profileMark
	m.mu.Unlock()
	if pm == nil || s == nil {
		return
	}
	if pid := s.ProfileID(); pid != "" && s.ProfileSaved() {
		pm.MarkUsed(pid, time.Now().UTC(), s.Sites())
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
	m.mu.Lock()
	var dead []*Session
	for id, s := range m.sessions {
		if s.State() != SessionRunning {
			continue
		}
		if s.IdleFor() > m.ttl {
			delete(m.sessions, id)
			for k, v := range m.byKey {
				if v == s {
					delete(m.byKey, k)
				}
			}
			if pid := s.ProfileID(); pid != "" {
				delete(m.profileUse, pid)
			}
			dead = append(dead, s)
		}
	}
	m.mu.Unlock()

	// 释放锁之后再 Stop：Stop 里有网络调用和进程等待，不能占着全局锁
	for _, s := range dead {
		s.Stop("空闲超时")
		m.markProfileUsed(s)
	}
}
