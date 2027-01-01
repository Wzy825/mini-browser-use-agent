package browser

import (
	"context"
	"encoding/json"
	"log"
	"time"
)

// Tabs 返回会话内 tab 列表（GET /api/v1/sessions/{id}/tabs 用）。
func (s *Session) Tabs() TabsResp {
	if s.tabs == nil {
		return TabsResp{SessionID: s.ID, Tabs: []Tab{}}
	}
	return s.tabs.Response(s.ID)
}

type tabTargetInfo struct {
	TargetID string `json:"targetId"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	OpenerID string `json:"openerId"`
}

func (s *Session) onTargetCreated(params json.RawMessage) {
	var p struct {
		TargetInfo tabTargetInfo `json:"targetInfo"`
	}
	if json.Unmarshal(params, &p) != nil || p.TargetInfo.Type != "page" || s.tabs == nil {
		return
	}
	if s.tabs.IDOf(p.TargetInfo.TargetID) != "" {
		_, _ = s.tabs.Upsert(p.TargetInfo.TargetID, p.TargetInfo.URL, p.TargetInfo.Title, "", false, time.Now())
		return
	}
	opener := ""
	if p.TargetInfo.OpenerID != "" {
		opener = s.tabs.IDOf(p.TargetInfo.OpenerID)
	}
	popup := p.TargetInfo.OpenerID != ""
	if _, err := s.tabs.Upsert(p.TargetInfo.TargetID, p.TargetInfo.URL, p.TargetInfo.Title, opener, popup, time.Now()); err != nil {
		log.Printf("browser tab limit: %v", err)
		return
	}
	go s.attachTab(p.TargetInfo.TargetID, popup)
}

func (s *Session) onTargetInfoChanged(params json.RawMessage) {
	var p struct {
		TargetInfo tabTargetInfo `json:"targetInfo"`
	}
	if json.Unmarshal(params, &p) != nil || p.TargetInfo.Type != "page" || s.tabs == nil {
		return
	}
	opener := ""
	if p.TargetInfo.OpenerID != "" {
		opener = s.tabs.IDOf(p.TargetInfo.OpenerID)
	}
	_, _ = s.tabs.Upsert(p.TargetInfo.TargetID, p.TargetInfo.URL, p.TargetInfo.Title, opener, p.TargetInfo.OpenerID != "", time.Now())
}

func (s *Session) onTargetDestroyed(params json.RawMessage) {
	var p struct {
		TargetID string `json:"targetId"`
	}
	if json.Unmarshal(params, &p) != nil || p.TargetID == "" || s.tabs == nil {
		return
	}
	gone, next := s.tabs.Remove(p.TargetID)
	s.mu.Lock()
	delete(s.tabSIDs, p.TargetID)
	wasActive := s.pageID == p.TargetID
	s.mu.Unlock()
	if gone == "" || !wasActive || next == "" {
		return
	}
	if targetID, err := s.tabs.Resolve(next); err == nil {
		_ = s.activateTarget(context.Background(), targetID, true)
	}
}

func (s *Session) attachTab(targetID string, makeActive bool) {
	if s.cdp == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var res struct {
		SessionID string `json:"sessionId"`
	}
	if err := s.cdp.Call(ctx, "", "Target.attachToTarget", map[string]any{
		"targetId": targetID, "flatten": true,
	}, &res); err != nil || res.SessionID == "" {
		log.Printf("browser tab attach %s: %v", targetID, err)
		return
	}
	s.mu.Lock()
	if s.tabSIDs == nil {
		s.tabSIDs = map[string]string{}
	}
	s.tabSIDs[targetID] = res.SessionID
	s.mu.Unlock()

	sctx, scancel := context.WithTimeout(context.Background(), 3*time.Second)
	_ = s.cdp.Call(sctx, res.SessionID, "Page.enable", nil, nil)
	_ = s.cdp.Call(sctx, res.SessionID, "Network.enable", nil, nil)
	scancel()

	if makeActive {
		_ = s.activateTarget(context.Background(), targetID, true)
	}
}

// activateTarget 把 active 切到 targetID：更新 pageID/pageSID、清元素与画面、screencast 切过去。
func (s *Session) activateTarget(ctx context.Context, targetID string, bringToFront bool) error {
	s.mu.RLock()
	sid := s.tabSIDs[targetID]
	oldSID := s.pageSID
	s.mu.RUnlock()
	if sid == "" {
		return NewCodeError(ErrTabNotFound, "tab 还没就绪")
	}
	tabID := s.tabs.IDOf(targetID)
	if tabID == "" {
		return NewCodeError(ErrTabNotFound, "tab 不存在")
	}
	if _, err := s.tabs.SetActive(tabID); err != nil {
		return err
	}
	if oldSID != "" && oldSID != sid {
		go func(old string) {
			cctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = s.cdp.Call(cctx, old, "Page.stopScreencast", nil, nil)
		}(oldSID)
	}
	s.mu.Lock()
	s.pageID, s.pageSID = targetID, sid
	s.mu.Unlock()
	s.invalidateElements()
	s.ClearLastFrame()
	// 新 tab 的主帧 id：Network 归因 / 下载过滤都按 active tab 的主帧来
	frameID := ""
	fctx, fcancel := context.WithTimeout(ctx, 2*time.Second)
	var ft struct {
		FrameTree struct {
			Frame struct {
				ID string `json:"id"`
			} `json:"frame"`
		} `json:"frameTree"`
	}
	if err := s.cdp.Call(fctx, sid, "Page.getFrameTree", nil, &ft); err == nil {
		frameID = ft.FrameTree.Frame.ID
	}
	fcancel()
	s.mu.Lock()
	s.mainFrameID = frameID
	s.mu.Unlock()
	s.resetNetState()
	cctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if bringToFront {
		_ = s.cdp.Call(cctx, sid, "Page.bringToFront", nil, nil)
	}
	_ = s.cdp.Call(cctx, sid, "Page.enable", nil, nil)
	_ = s.cdp.Call(cctx, sid, "Page.startScreencast", map[string]any{
		"format": "jpeg", "quality": 70,
		"maxWidth": 1440, "maxHeight": 900, "everyNthFrame": 1,
	}, nil)
	return nil
}

// FocusTab 切换活动 tab，返回旧/新 tab 信息用于计算 change。
func (s *Session) FocusTab(ctx context.Context, tabID string) (fromTabID, fromURL, toTabID, toURL string, err error) {
	if s.tabs == nil {
		return "", "", "", "", NewCodeError(ErrTabNotFound, "会话没有 tab")
	}
	cur := s.Tabs()
	fromTabID = cur.ActiveTabID
	for _, t := range cur.Tabs {
		if t.Active {
			fromURL = t.URL
		}
	}
	targetID, rerr := s.tabs.Resolve(tabID)
	if rerr != nil {
		return "", "", "", "", rerr
	}
	if aerr := s.activateTarget(ctx, targetID, true); aerr != nil {
		return "", "", "", "", aerr
	}
	next := s.Tabs()
	for _, t := range next.Tabs {
		if t.Active {
			toTabID, toURL = t.TabID, t.URL
		}
	}
	return fromTabID, fromURL, toTabID, toURL, nil
}
