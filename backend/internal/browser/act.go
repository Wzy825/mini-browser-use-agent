package browser

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Act 执行动作。当前支持 open / click / type。
func (s *Session) Act(ctx context.Context, req ActReq) (ActResp, error) {
	if s.State() != SessionRunning {
		return ActResp{}, NewCodeError(ErrSessionNotReady, "会话不在运行中: "+s.State())
	}
	s.inputMu.Lock()
	defer s.inputMu.Unlock()
	if holder := s.Holder(); strings.HasPrefix(holder, HolderHumanPrefix) {
		return ActResp{}, NewCodeError(ErrLeaseHeld, "人工接管中，Agent 暂不能执行动作: "+holder)
	}
	resp := ActResp{
		RunID:     req.RunID,
		SessionID: s.ID,
		StepNo:    req.StepNo,
	}
	var err error
	var out ActResp
	defer func() { s.endDownloads(out.Change == ChangeNavigated) }()
	switch req.Action.Type {
	case ActionOpen:
		out, err = s.actOpen(ctx, resp, req.Action)
	case ActionClick:
		out, err = s.actClick(ctx, resp, req.Action)
	case ActionType:
		out, err = s.actType(ctx, resp, req.Action)
	case ActionFocusTab:
		out, err = s.actFocusTab(ctx, resp, req.Action)
	default:
		return ActResp{}, NewCodeError(ErrInvalidInput,
			"当前只支持 open / click / type,收到: "+req.Action.Type)
	}
	if err != nil {
		return out, err
	}
	// 只归档当前动作的下载。
	if refs := s.collectDownloads(ctx, req.RunID, req.StepNo); len(refs) > 0 {
		out.Artifacts = append(out.Artifacts, refs...)
	}
	// 成功动作的步骤截图（失败截图仍走 CaptureFailures/SQLite）
	if out.Status == ActOK {
		s.addStepScreenshot(ctx, req.RunID, req.StepNo, &out)
	}
	return out, nil
}

// resolveElement 把会话内编号查成 backendNodeId；过期 → stale，没见过 → not_found。
func (s *Session) resolveElement(id string) (int, *ActionError) {
	s.obsMu.Lock()
	nodeID, ok := s.elemByID[id]
	known := s.knownIDs[id]
	at := s.elemAt
	s.obsMu.Unlock()
	if !ok {
		if known {
			return 0, NewActionError(ErrStaleElement, "元素编号已过期，请重新 observe: "+id)
		}
		return 0, NewActionError(ErrNotFound, "元素编号不存在: "+id)
	}
	if time.Since(at) > time.Duration(DefaultStaleAfterMS)*time.Millisecond {
		return 0, NewActionError(ErrStaleElement, "元素编号已过期，请重新 observe: "+id)
	}
	return nodeID, nil
}

func (s *Session) resetNetState() {
	s.mu.Lock()
	s.netStatus = 0
	s.netErrText = ""
	s.mainRequestID = ""
	s.mu.Unlock()
}

func (s *Session) netState() (int, string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.netStatus, s.netErrText
}

// navError 把导航结果归因成具体码；failed=false 表示页面正常加载。
func navError(curURL string, status int, errText string) (code, message string, failed bool) {
	if strings.HasPrefix(curURL, "chrome-error://") {
		return mapNavErrText(errText)
	}
	switch {
	case status == 401:
		return ErrNavLoginRequired, "目标页面需要登录（HTTP 401）", true
	case status == 403:
		return ErrNavWAF, "目标页面拒绝访问（HTTP 403，可能被 WAF 拦截）", true
	case status >= 400:
		return ErrNavigationFailed, fmt.Sprintf("目标页面返回 HTTP %d", status), true
	}
	return "", "", false
}

func mapNavErrText(errText string) (string, string, bool) {
	switch {
	case strings.Contains(errText, "ERR_CERT") || strings.Contains(errText, "ERR_SSL"):
		return ErrNavTLS, "HTTPS 证书校验失败: " + errText, true
	case strings.Contains(errText, "ERR_NAME") || strings.Contains(errText, "ERR_DNS"):
		return ErrNavDNS, "域名解析失败: " + errText, true
	case strings.Contains(errText, "TIMED_OUT") || strings.Contains(errText, "ERR_TIMEOUT"):
		return ErrNavTimeout, "导航超时: " + errText, true
	case errText != "":
		return ErrNavigationFailed, "导航失败: " + errText, true
	default:
		return ErrNavigationFailed, "导航失败（未知原因）", true
	}
}

// actOpen：导航到一个地址，等加载完；失败按导航错误分码。
func (s *Session) actOpen(ctx context.Context, resp ActResp, a Action) (ActResp, error) {
	s.resetNetState()
	s.ClearLastFrame() // 切页清画面
	s.beginDownloads(a.URL)

	if err := s.cdp.Call(ctx, s.pageSID, "Page.navigate",
		map[string]any{"url": a.URL}, nil); err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNavigationFailed, err.Error())
		return resp, nil
	}

	s.waitReady(ctx, 10*time.Second)

	var curURL string
	var r struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Runtime.evaluate", map[string]any{
		"expression": "location.href", "returnByValue": true,
	}, &r); err == nil {
		curURL = r.Result.Value
	}
	status, errText := s.netState()
	if code, msg, failed := navError(curURL, status, errText); failed {
		resp.Status = ActFailed
		resp.Error = NewActionError(code, msg)
		return resp, nil
	}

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

// actClick：编号 → 节点 → 滚入视口 → 中心点 → 命中测试 → 鼠标事件 → 前后比较。
func (s *Session) actClick(ctx context.Context, resp ActResp, a Action) (ActResp, error) {
	nodeID, ae := s.resolveElement(a.ElementID)
	if ae != nil {
		resp.Status = ActFailed
		resp.Error = ae
		return resp, nil
	}

	before, err := s.Observe(ctx, resp.StepNo)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNavigationFailed, "点击前读页面失败: "+err.Error())
		return resp, nil
	}

	if err := s.cdp.Call(ctx, s.pageSID, "DOM.scrollIntoViewIfNeeded",
		map[string]any{"backendNodeId": nodeID}, nil); err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrStaleElement, "元素已不存在: "+err.Error())
		return resp, nil
	}

	x, y, err := s.elementCenter(ctx, nodeID)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrTargetHidden, "元素不可见或没有布局盒: "+err.Error())
		return resp, nil
	}

	hit, err := s.hitTest(ctx, nodeID, x, y)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrTargetHidden, "命中测试失败: "+err.Error())
		return resp, nil
	}
	if !hit.OK {
		resp.Status = ActFailed
		resp.Error = NewCoveredError("点击目标被遮挡: "+hit.Role+" "+hit.Name, ElementRef{
			ID: hit.ID, Role: hit.Role, Name: hit.Name,
		})
		return resp, nil
	}

	s.beginDownloads(hit.Href)
	for _, typ := range []string{"mousePressed", "mouseReleased"} {
		if err := s.cdp.Call(ctx, s.pageSID, "Input.dispatchMouseEvent", map[string]any{
			"type": typ, "x": x, "y": y, "button": "left", "clickCount": 1,
		}, nil); err != nil {
			resp.Status = ActFailed
			resp.Error = NewActionError(ErrNavigationFailed, "派发鼠标事件失败: "+err.Error())
			return resp, nil
		}
	}

	s.waitReady(ctx, 3*time.Second)
	after, err := s.Observe(ctx, resp.StepNo)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNavigationFailed, "点击后读页面失败: "+err.Error())
		return resp, nil
	}

	resp.Status = ActOK
	resp.Change = changeOf(before, after)
	resp.URL = after.URL
	resp.Title = after.Title
	resp.Observed = after
	return resp, nil
}

// actType：编号 → 节点 → focus → 全选 → insertText → 末字符 key → 前后比较。
func (s *Session) actType(ctx context.Context, resp ActResp, a Action) (ActResp, error) {
	nodeID, ae := s.resolveElement(a.ElementID)
	if ae != nil {
		resp.Status = ActFailed
		resp.Error = ae
		return resp, nil
	}
	// 目标必须是能真正接收文本的控件（非只读、非禁用）
	ed, err := s.checkEditable(ctx, nodeID)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrDisabled, "检查输入框可编辑性失败: "+err.Error())
		return resp, nil
	}
	if !ed.OK {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrDisabled, "目标不可编辑: "+ed.Reason)
		return resp, nil
	}
	before, err := s.Observe(ctx, resp.StepNo)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNavigationFailed, "输入前读页面失败: "+err.Error())
		return resp, nil
	}

	if err := s.cdp.Call(ctx, s.pageSID, "DOM.scrollIntoViewIfNeeded",
		map[string]any{"backendNodeId": nodeID}, nil); err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrStaleElement, "元素已不存在: "+err.Error())
		return resp, nil
	}
	if err := s.cdp.Call(ctx, s.pageSID, "DOM.focus",
		map[string]any{"backendNodeId": nodeID}, nil); err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrStaleElement, "聚焦输入框失败: "+err.Error())
		return resp, nil
	}
	if err := s.selectAll(ctx, nodeID); err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrStaleElement, "全选输入框内容失败: "+err.Error())
		return resp, nil
	}
	s.beginDownloads("")
	if err := s.cdp.Call(ctx, s.pageSID, "Input.insertText",
		map[string]any{"text": a.Text}, nil); err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNavigationFailed, "输入文本失败: "+err.Error())
		return resp, nil
	}
	// 回读确认：文本真的进了这个元素，而不是被只读/禁用吞掉
	got, err := s.readElementValue(ctx, nodeID)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrDisabled, "回读输入值失败: "+err.Error())
		return resp, nil
	}
	if got != a.Text {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrDisabled, "输入未生效（回读不一致）")
		return resp, nil
	}
	if runes := []rune(a.Text); len(runes) > 0 {
		last := string(runes[len(runes)-1])
		_ = s.cdp.Call(ctx, s.pageSID, "Input.dispatchKeyEvent",
			map[string]any{"type": "rawKeyDown", "key": last}, nil)
		_ = s.cdp.Call(ctx, s.pageSID, "Input.dispatchKeyEvent",
			map[string]any{"type": "keyUp", "key": last}, nil)
	}

	s.waitReady(ctx, 3*time.Second)
	after, err := s.Observe(ctx, resp.StepNo)
	if err != nil {
		resp.Status = ActFailed
		resp.Error = NewActionError(ErrNavigationFailed, "输入后读页面失败: "+err.Error())
		return resp, nil
	}

	resp.Status = ActOK
	resp.Change = changeOf(before, after)
	resp.URL = after.URL
	resp.Title = after.Title
	resp.Observed = after
	return resp, nil
}

func (s *Session) selectAll(ctx context.Context, backendNodeID int) error {
	objID, err := s.resolveObjectID(ctx, backendNodeID)
	if err != nil {
		return err
	}
	defer func() {
		_ = s.cdp.Call(ctx, s.pageSID, "Runtime.releaseObject",
			map[string]any{"objectId": objID}, nil)
	}()
	var out struct{}
	return s.cdp.Call(ctx, s.pageSID, "Runtime.callFunctionOn", map[string]any{
		"objectId": objID,
		"functionDeclaration": `function () {
			if (typeof this.select === 'function') { this.select(); return true; }
			const range = document.createRange();
			range.selectNodeContents(this);
			const sel = getSelection();
			sel.removeAllRanges();
			sel.addRange(range);
			return true;
		}`,
		"returnByValue": true,
	}, &out)
}

func changeOf(before, after *PageSnapshot) string {
	switch {
	case before.URL != after.URL:
		return ChangeNavigated
	case digestOf(before) != digestOf(after):
		return ChangeChanged
	default:
		return ChangeNoChange
	}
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

type hitResult struct {
	OK   bool   `json:"ok"`
	Href string `json:"href"`
	ID   string `json:"id"`
	Role string `json:"role"`
	Name string `json:"name"`
}

// hitTest 判断 (x,y) 是否命中目标；没命中带回盖在上面的元素。
func (s *Session) hitTest(ctx context.Context, backendNodeID int, x, y float64) (hitResult, error) {
	objID, err := s.resolveObjectID(ctx, backendNodeID)
	if err != nil {
		return hitResult{}, err
	}
	defer func() {
		_ = s.cdp.Call(ctx, s.pageSID, "Runtime.releaseObject",
			map[string]any{"objectId": objID}, nil)
	}()

	var out struct {
		Result struct {
			Value *hitResult `json:"value"`
		} `json:"result"`
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Runtime.callFunctionOn", map[string]any{
		"objectId": objID,
		"functionDeclaration": `function (x, y) {
			const el = document.elementFromPoint(x, y);
			if (!el) return {ok: false, id: '', role: '', name: '该位置没有可点击元素'};
			const target = this;
			const hit = target === el ||
				(target.contains && target.contains(el)) ||
				(el.contains && el.contains(target));
			if (hit) {
				const href = el.closest('a[href], area[href]')?.href;
				return {ok: true, href: typeof href === 'string' ? href : ''};
			}
			const role = el.getAttribute('role') || (el.tagName || '').toLowerCase();
			const name = ((el.getAttribute('aria-label') || el.innerText || el.textContent || '') + '').trim().slice(0, 80);
			return {ok: false, id: el.id || '', role: role, name: name};
		}`,
		"arguments":     []any{map[string]any{"value": x}, map[string]any{"value": y}},
		"returnByValue": true,
	}, &out); err != nil {
		return hitResult{}, err
	}
	if out.Result.Value == nil {
		return hitResult{}, fmt.Errorf("命中测试无返回值")
	}
	return *out.Result.Value, nil
}

func (s *Session) resolveObjectID(ctx context.Context, backendNodeID int) (string, error) {
	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := s.cdp.Call(ctx, s.pageSID, "DOM.resolveNode",
		map[string]any{"backendNodeId": backendNodeID}, &resolved); err != nil {
		return "", err
	}
	if resolved.Object.ObjectID == "" {
		return "", fmt.Errorf("resolveNode 没有返回 objectId")
	}
	return resolved.Object.ObjectID, nil
}

type editableCheck struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason"`
}

// checkEditable 判断目标是否是可编辑文本控件（非只读/非禁用）。
func (s *Session) checkEditable(ctx context.Context, backendNodeID int) (editableCheck, error) {
	objID, err := s.resolveObjectID(ctx, backendNodeID)
	if err != nil {
		return editableCheck{}, err
	}
	defer func() {
		_ = s.cdp.Call(ctx, s.pageSID, "Runtime.releaseObject",
			map[string]any{"objectId": objID}, nil)
	}()
	var out struct {
		Result struct {
			Value *editableCheck `json:"value"`
		} `json:"result"`
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Runtime.callFunctionOn", map[string]any{
		"objectId": objID,
		"functionDeclaration": `function () {
			const el = this;
			const tag = (el.tagName || '').toLowerCase();
			if (tag === 'input') {
				const type = (el.getAttribute('type') || 'text').toLowerCase();
				const nonText = ['button','submit','reset','checkbox','radio','file','hidden','image','range','color'];
				if (nonText.includes(type)) return {ok: false, reason: '不是文本输入框（type=' + type + '）'};
				if (el.disabled) return {ok: false, reason: '输入框被禁用'};
				if (el.readOnly) return {ok: false, reason: '输入框只读'};
				return {ok: true, reason: ''};
			}
			if (tag === 'textarea') {
				if (el.disabled) return {ok: false, reason: '输入框被禁用'};
				if (el.readOnly) return {ok: false, reason: '输入框只读'};
				return {ok: true, reason: ''};
			}
			const ce = el.getAttribute && el.getAttribute('contenteditable');
			if (el.isContentEditable || ce === '' || ce === 'true' || ce === 'plaintext-only') {
				return {ok: true, reason: ''};
			}
			return {ok: false, reason: '目标不是可编辑元素（' + tag + '）'};
		}`,
		"returnByValue": true,
	}, &out); err != nil {
		return editableCheck{}, err
	}
	if out.Result.Value == nil {
		return editableCheck{}, fmt.Errorf("可编辑性检查无返回值")
	}
	return *out.Result.Value, nil
}

// readElementValue 读回 input/textarea 的 value 或 contenteditable 的文本。
func (s *Session) readElementValue(ctx context.Context, backendNodeID int) (string, error) {
	objID, err := s.resolveObjectID(ctx, backendNodeID)
	if err != nil {
		return "", err
	}
	defer func() {
		_ = s.cdp.Call(ctx, s.pageSID, "Runtime.releaseObject",
			map[string]any{"objectId": objID}, nil)
	}()
	var out struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Runtime.callFunctionOn", map[string]any{
		"objectId": objID,
		"functionDeclaration": `function () {
			const el = this;
			const tag = (el.tagName || '').toLowerCase();
			if ((tag === 'input' || tag === 'textarea') && typeof el.value === 'string') return el.value;
			return (el.innerText ?? el.textContent ?? '') + '';
		}`,
		"returnByValue": true,
	}, &out); err != nil {
		return "", err
	}
	return out.Result.Value, nil
}

// actFocusTab 切换活动 tab；切换后旧页面元素编号作废，画面切到新 tab。
func (s *Session) actFocusTab(ctx context.Context, resp ActResp, a Action) (ActResp, error) {
	fromTab, fromURL, toTab, toURL, err := s.FocusTab(ctx, a.TabID)
	if err != nil {
		code := ErrTabNotFound
		if ce, ok := err.(*CodeError); ok && ce.Code != "" {
			code = ce.Code
		}
		resp.Status = ActFailed
		resp.Error = NewActionError(code, err.Error())
		return resp, nil
	}
	resp.Status = ActOK
	resp.Change = TabSwitchChange(fromTab, toTab, PageRef{URL: fromURL}, PageRef{URL: toURL})
	resp.URL = toURL
	return resp, nil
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

// digestOf 粗略"页面摘要"，判断前后变化（含输入框的值）。
func digestOf(p *PageSnapshot) string {
	var b strings.Builder
	b.WriteString(p.Title)
	for _, e := range p.Elements {
		b.WriteString("|")
		b.WriteString(e.Role)
		b.WriteString(":")
		b.WriteString(e.Name)
		b.WriteString("=")
		b.WriteString(e.Value)
	}
	return b.String()
}
