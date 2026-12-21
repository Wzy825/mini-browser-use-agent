package browser

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Act 执行动作。最小版只支持 open 和 click。
func (s *Session) Act(ctx context.Context, req ActReq) (ActResp, error) {
	if s.State() != SessionRunning {
		return ActResp{}, NewCodeError(ErrSessionNotReady, "会话不在运行中: "+s.State())
	}

	resp := ActResp{
		RunID:     req.RunID,
		SessionID: s.ID,
		StepNo:    req.StepNo,
	}

	switch req.Action.Type {
	case ActionOpen:
		return s.actOpen(ctx, resp, req.Action)
	case ActionClick:
		return s.actClick(ctx, resp, req.Action)
	default:
		return ActResp{}, NewCodeError(ErrInvalidInput,
			"当前只支持 open 和 click，收到: "+req.Action.Type)
	}
}

// actOpen：导航到一个地址，等加载完，再读一次页面。
func (s *Session) actOpen(ctx context.Context, resp ActResp, a Action) (ActResp, error) {
	if err := s.cdp.Call(ctx, s.pageSID, "Page.navigate",
		map[string]any{"url": a.URL}, nil); err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNavigationFailed, err.Error())
		return resp, nil
	}

	s.waitReady(ctx, 10*time.Second)

	snap, err := s.Observe(ctx, resp.StepNo)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNavigationFailed, "导航后读页面失败: "+err.Error())
		return resp, nil
	}

	resp.Status = ActOK
	resp.Change = ChangeNavigated
	resp.URL = snap.URL
	resp.Title = snap.Title
	resp.Observed = snap
	return resp, nil
}

// actClick：编号 → 对应节点 → 滚动到可见位置 → 取得中心点 → 按下并抬起 → 比较前后页面。
func (s *Session) actClick(ctx context.Context, resp ActResp, a Action) (ActResp, error) {
	// ① 用【上一次 observe】的映射把编号查成 backendNodeId；过期 → stale，不认识 → not_found
	s.obsMu.Lock()
	nodeID, ok := s.elemByID[a.ElementID]
	known := s.knownIDs[a.ElementID]
	at := s.elemAt
	s.obsMu.Unlock()
	if !ok {
		if known {
			resp.Status = ActFailed
			resp.Error = NewActionError(ErrStaleElement, "元素编号已过期，请重新 observe: "+a.ElementID)
			return resp, nil
		}
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNotFound, "元素编号不存在: "+a.ElementID)
		return resp, nil
	}
	if time.Since(at) > time.Duration(DefaultStaleAfterMS)*time.Millisecond {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrStaleElement, "元素编号已过期，请重新 observe: "+a.ElementID)
		return resp, nil
	}

	// ② 点击前的快照（同时会刷新 elemByID，但 nodeID 已经拿到手了）
	before, err := s.Observe(ctx, resp.StepNo)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNavigationFailed, "点击前读页面失败: "+err.Error())
		return resp, nil
	}

	// ③ 滚进视口（节点已被移除会报错 → stale）
	if err := s.cdp.Call(ctx, s.pageSID, "DOM.scrollIntoViewIfNeeded",
		map[string]any{"backendNodeId": nodeID}, nil); err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrStaleElement, "元素已不存在: "+err.Error())
		return resp, nil
	}

	// ④ 取盒子算中心点
	x, y, err := s.elementCenter(ctx, nodeID)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrTargetHidden, "元素不可见或没有布局盒: "+err.Error())
		return resp, nil
	}

	// ⑤ 按下 + 抬起（缺一个就不算点击）
	for _, typ := range []string{"mousePressed", "mouseReleased"} {
		if err := s.cdp.Call(ctx, s.pageSID, "Input.dispatchMouseEvent", map[string]any{
			"type": typ, "x": x, "y": y, "button": "left", "clickCount": 1,
		}, nil); err != nil {
			resp.Status = ActFailed
			resp.Error = NewActionError(ErrNavigationFailed, "派发鼠标事件失败: "+err.Error())
			return resp, nil
		}
	}

	// ⑥ 给页面一点反应时间，再读一次
	s.waitReady(ctx, 3*time.Second)
	after, err := s.Observe(ctx, resp.StepNo)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNavigationFailed, "点击后读页面失败: "+err.Error())
		return resp, nil
	}

	// ⑦ 三态判定：URL 变了 = navigated；页面内容变了 = changed；都没变 = no_change
	switch {
	case before.URL != after.URL:
		resp.Change = ChangeNavigated
	case digestOf(before) != digestOf(after):
		resp.Change = ChangeChanged
	default:
		resp.Change = ChangeNoChange
	}
	resp.Status = ActOK
	resp.URL = after.URL
	resp.Title = after.Title
	resp.Observed = after
	return resp, nil
}

// elementCenter 用 content quad 的四点平均当中心点（CSS 像素，相对视口）。
func (s *Session) elementCenter(ctx context.Context, backendNodeID int) (float64, float64, error) {
	var box struct {
		Model struct {
			Content []float64 `json:"content"`
		} `json:"model"`
	}
	if err := s.cdp.Call(ctx, s.pageSID, "DOM.getBoxModel",
		map[string]any{"backendNodeId": backendNodeID}, &box); err != nil {
		return 0, 0, err
	}
	q := box.Model.Content
	if len(q) != 8 {
		return 0, 0, fmt.Errorf("content quad 长度异常: %d", len(q))
	}
	return (q[0] + q[2] + q[4] + q[6]) / 4, (q[1] + q[3] + q[5] + q[7]) / 4, nil
}

// waitReady 轮询 document.readyState，直到 complete 或超时（超时不报错，继续往下走）。
func (s *Session) waitReady(ctx context.Context, max time.Duration) {
	deadline := time.Now().Add(max)
	for time.Now().Before(deadline) {
		var r struct {
			Result struct {
				Value string `json:"value"`
			} `json:"result"`
		}
		if err := s.cdp.Call(ctx, s.pageSID, "Runtime.evaluate", map[string]any{
			"expression": "document.readyState", "returnByValue": true,
		}, &r); err == nil && r.Result.Value == "complete" {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// digestOf 粗略的"页面摘要"，只用于比较前后是否变化。
func digestOf(p *PageSnapshot) string {
	var b strings.Builder
	b.WriteString(p.Title)
	for _, e := range p.Elements {
		b.WriteString("|")
		b.WriteString(e.Role)
		b.WriteString(":")
		b.WriteString(e.Name)
	}
	return b.String()
}
