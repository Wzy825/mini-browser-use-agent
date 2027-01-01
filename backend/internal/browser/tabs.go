package browser

import (
	"fmt"
	"sync"
	"time"
)

// tabs.go 维护会话内的 tab 集合：枚举、差分、切换、上限。
// tab是会话内可操作页面的快照
type Tab struct {
	TabID     string `json:"tab_id"`                  // ⑥ 会话内 id，跨两次观察稳定
	URL       string `json:"url"`                     // ④ 状态
	Title     string `json:"title"`                   // ④ 状态
	Active    bool   `json:"active"`                  // ② 由 snapshotLocked 填，不由外部写
	OpenerID  string `json:"opener_tab_id,omitempty"` // ⑥ 谁开的；⑦ 回退目标就是它
	Popup     bool   `json:"popup"`                   // ⑥ window.open / target=_blank
	Loading   bool   `json:"loading,omitempty"`       // ④ 状态
	CreatedAt string `json:"created_at"`              // ④ 状态
}

const TabLimit = 10

// 有哪些窗口，在哪个窗口
type TabsResp struct {
	SessionID   string `json:"session_id"`
	ActiveTabID string `json:"active_tab_id"`
	TabCount    int    `json:"tab_count"`
	Tabs        []Tab  `json:"tabs"`
}

// 状态容器
type tabState struct {
	mu       sync.RWMutex
	order    []string
	byID     map[string]*Tab
	targetOf map[string]string
	idOf     map[string]string
	active   string
	next     int
}

func newTabState() *tabState {
	return &tabState{
		byID:     map[string]*Tab{},
		targetOf: map[string]string{},
		idOf:     map[string]string{},
	}
}
func (s *tabState) Upsert(targetID, url, title, openerTabID string, popup bool, now time.Time) (Tab, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.idOf[targetID]
	if !ok {
		if len(s.order) >= TabLimit {
			return Tab{}, NewCodeError(ErrTabLimitExceeded,
				fmt.Sprintf("单会话最多 %d 个 tab(当前 %d)，先关一个再开", TabLimit, len(s.order)))
		}
		// [⑥] 分配一个新 id
		s.next++
		id = fmt.Sprintf("t%d", s.next)

		// [⑥] 双向映射
		s.idOf[targetID] = id
		s.targetOf[id] = targetID

		// [①] 进枚举列表
		s.order = append(s.order, id)
		s.byID[id] = &Tab{TabID: id, OpenerID: openerTabID, Popup: popup,
			CreatedAt: now.UTC().Format(time.RFC3339)}
		// [②] 第一个 tab 自动成为 active（否则会话没有"当前窗口"）
		if s.active == "" {
			s.active = id
		}
	}
	t := s.byID[id]

	// [④] 状态刷新：空串不覆盖（CDP 有时给空 title）
	if url != "" {
		t.URL = url
	}
	if title != "" {
		t.Title = title
	}
	return *t, nil
}
func (s *tabState) Remove(targetID string) (gone string, nextActive string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.idOf[targetID]
	// [⑩] 没见过的 target，等于没关
	if !ok {
		return "", s.active
	}
	gone = id
	prev := s.snapshotLocked()
	delete(s.idOf, targetID)
	delete(s.targetOf, id)
	delete(s.byID, id)
	for i, x := range s.order {
		if x == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	// [⑪] 只有关掉的是 active 才需要选接班人
	if s.active == id {
		s.active = afterClose(prev, id)
	}
	return gone, s.active
}
func afterClose(prev []Tab, closedID string) string {
	closed := -1
	for i, t := range prev {
		if t.TabID == closedID {
			closed = i
			// [⑦] 第一条规则：关的是弹窗 → 回到 opener
			if t.OpenerID != "" {
				for _, o := range prev {
					if o.TabID == t.OpenerID {
						return o.OpenerID // 注意这里！
					}
				}
			}
			break
		}
	}
	// [⑪] 第二条规则：原顺序里的前一个
	if closed > 0 {
		return prev[closed-1].TabID
	}
	// [⑪] 第三条规则：第一个还活着的
	for _, t := range prev {
		if t.TabID != closedID {
			return t.TabID
		}
	}

	// [⑪] 全关完了 → active 为空
	return ""
}
func (s *tabState) snapshotLocked() []Tab {
	out := make([]Tab, 0, len(s.order))
	for _, id := range s.order {
		t := *s.byID[id]
		t.Active = id == s.active
		out = append(out, t)
	}
	return out
}
func (s *tabState) Snapshot() ([]Tab, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshotLocked(), s.active
}
func (s *tabState) Response(sessionID string) TabsResp {
	tabs, active := s.Snapshot()
	if tabs == nil {
		tabs = []Tab{}
	}
	return TabsResp{SessionID: sessionID, ActiveTabID: active, TabCount: len(tabs), Tabs: tabs}
}

// IDOf 由 targetId 查 tabId（未知返回空）。
func (s *tabState) IDOf(targetID string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.idOf[targetID]
}
func (s *tabState) Resolve(tabID string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if tabID == "" {
		tabID = s.active
	}
	if tabID == "" {
		return "", NewCodeError(ErrTabNotFound, "会话当前没有可用 tab")
	}

	target, ok := s.targetOf[tabID]
	if !ok {
		return "", NewCodeError(ErrTabNotFound, fmt.Sprintf("tab %q 不存在，重读 tabs 拿新编号", tabID))
	}
	return target, nil
}
func (s *tabState) SetActive(tabID string) (prev string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.targetOf[tabID]; !ok {
		return s.active, NewCodeError(ErrTabNotFound, fmt.Sprintf("tab %q 不存在", tabID))
	}

	prev, s.active = s.active, tabID
	return prev, nil
}
func DiffTabs(prev, cur []Tab) (opened []Tab, closed []string) {
	prevSet := make(map[string]struct{}, len(prev))
	for _, t := range prev {
		prevSet[t.TabID] = struct{}{}
	}
	curSet := make(map[string]struct{}, len(cur))
	for _, t := range cur {
		curSet[t.TabID] = struct{}{}
		if _, ok := prevSet[t.TabID]; !ok {
			opened = append(opened, t)
		}
	}
	for _, t := range prev {
		if _, ok := curSet[t.TabID]; !ok {
			closed = append(closed, t.TabID)
		}
	}
	return opened, closed
}
func TabSwitchChange(fromTabID, toTabID string, from, to PageRef) string {
	if fromTabID == toTabID {
		return ChangeNoChange
	}
	if from.URL != to.URL {
		return ChangeNavigated
	}
	return ChangeChanged
}
