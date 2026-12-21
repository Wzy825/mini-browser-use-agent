package browser

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// 可交互角色白名单（最小版；Q1 实测后再扩）
var interactiveRoles = map[string]bool{
	"button": true, "link": true, "textbox": true, "searchbox": true,
	"checkbox": true, "radio": true, "combobox": true, "menuitem": true,
	"tab": true, "switch": true, "slider": true, "spinbutton": true,
}

type axNode struct {
	Ignored          bool `json:"ignored"`
	BackendDOMNodeID int  `json:"backendDOMNodeId"`
	Role             struct {
		Value string `json:"value"`
	} `json:"role"`
	Name struct {
		Value string `json:"value"`
	} `json:"name"`
	Properties []struct {
		Name  string `json:"name"`
		Value struct {
			Value any `json:"value"`
		} `json:"value"`
	} `json:"properties"`
}

type frameTreeNode struct {
	Frame struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	} `json:"frame"`
	ChildFrames []frameTreeNode `json:"childFrames"`
}

// Observe 读一页：AX 树（主帧 + 同源子帧）→ 可交互元素清单（带会话内编号 e1/e2…）。
// 编号每次 observe 重排、跨两次不复用；旧编号由 act 判为 stale_element。
func (s *Session) Observe(ctx context.Context, stepNo int) (*PageSnapshot, error) {
	// ① 帧树：拿主帧 id + 子帧列表（失败不影响主流程）
	var ft struct {
		FrameTree frameTreeNode `json:"frameTree"`
	}
	_ = s.cdp.Call(ctx, s.pageSID, "Page.getFrameTree", nil, &ft)
	mainFrameID := ft.FrameTree.Frame.ID

	// ② 主帧 AX 树
	var tree struct {
		Nodes []axNode `json:"nodes"`
	}
	var err error
	if mainFrameID != "" {
		err = s.cdp.Call(ctx, s.pageSID, "Accessibility.getFullAXTree",
			map[string]any{"frameId": mainFrameID}, &tree)
	} else {
		err = s.cdp.Call(ctx, s.pageSID, "Accessibility.getFullAXTree", nil, &tree)
	}
	if err != nil {
		// 有的版本不支持 frameId 参数，退回全页树
		if err = s.cdp.Call(ctx, s.pageSID, "Accessibility.getFullAXTree", nil, &tree); err != nil {
			return nil, err
		}
	}

	// ③ url + title 一次 evaluate 拿两个
	var meta struct {
		Result struct {
			Value *struct {
				URL   string `json:"url"`
				Title string `json:"title"`
			} `json:"value"`
		} `json:"result"`
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Runtime.evaluate", map[string]any{
		"expression":    "({url: location.href, title: document.title})",
		"returnByValue": true,
	}, &meta); err != nil {
		return nil, fmt.Errorf("读取页面地址和标题: %w", err)
	}
	if meta.Result.Value == nil {
		return nil, fmt.Errorf("浏览器未返回页面地址和标题")
	}

	snap := &PageSnapshot{
		SessionID: s.ID,
		StepNo:    stepNo,
		URL:       meta.Result.Value.URL,
		Title:     meta.Result.Value.Title,
	}
	s.obsMu.Lock()
	n := s.elemSeq // 从上次编号继续，跨 observe 不复用
	s.obsMu.Unlock()

	m := map[string]int{}
	seen := map[int]bool{}
	s.appendElements(ctx, tree.Nodes, "", m, seen, &n, &snap.Elements)

	// ④ 子帧：同源合并；跨域只声明"读不到"
	s.walkFrames(ctx, ft.FrameTree.ChildFrames, snap.URL, m, seen, &n, &snap.Elements)

	snap.Normalize(time.Now())

	s.obsMu.Lock()
	s.elemSeq = n
	s.elemByID = m
	if s.knownIDs == nil {
		s.knownIDs = map[string]bool{}
	}
	for id := range m {
		s.knownIDs[id] = true
	}
	s.elemAt = time.Now()
	s.obsMu.Unlock()
	s.Touch()
	return snap, nil
}

// appendElements 把一帧 AX 树里可交互、可见、有名字的节点追加进 elements。
func (s *Session) appendElements(ctx context.Context, nodes []axNode, frameURL string,
	m map[string]int, seen map[int]bool, n *int, out *[]Element) {
	for _, node := range nodes {
		if node.Ignored || node.BackendDOMNodeID == 0 {
			continue
		}
		if seen[node.BackendDOMNodeID] {
			continue // 主帧与子帧可能重复返回同一节点
		}
		role := node.Role.Value
		if !interactiveRoles[role] {
			continue
		}
		name := strings.TrimSpace(node.Name.Value)
		if name == "" {
			continue // 没有可读名字的元素，模型选了也解释不清
		}
		if !s.isVisible(ctx, node.BackendDOMNodeID) {
			continue // 隐藏 / 透明度 0 / 没有布局盒
		}
		seen[node.BackendDOMNodeID] = true

		*n++
		id := fmt.Sprintf("e%d", *n)
		m[id] = node.BackendDOMNodeID

		el := Element{ID: id, Role: role, Name: name}
		if frameURL != "" {
			el.Frame = frameURL
		}
		for _, p := range node.Properties {
			switch p.Name {
			case "disabled":
				if b, ok := p.Value.Value.(bool); ok {
					el.Disabled = b
				}
			case "checked":
				if str, ok := p.Value.Value.(string); ok {
					v := str == "true"
					el.Checked = &v
				}
			}
		}
		*out = append(*out, el)
	}
}

// walkFrames 遍历子帧：同源读 AX 树合并；跨域加一条"读不到"的声明。
func (s *Session) walkFrames(ctx context.Context, children []frameTreeNode, mainURL string,
	m map[string]int, seen map[int]bool, n *int, out *[]Element) {
	for _, fr := range children {
		frameURL := fr.Frame.URL
		if isSameOriginURL(mainURL, frameURL) {
			var tree struct {
				Nodes []axNode `json:"nodes"`
			}
			if err := s.cdp.Call(ctx, s.pageSID, "Accessibility.getFullAXTree",
				map[string]any{"frameId": fr.Frame.ID}, &tree); err == nil {
				s.appendElements(ctx, tree.Nodes, frameURL, m, seen, n, out)
			}
		} else {
			// 跨域读不到：显式声明，不进 elemByID（点了会 not_found）
			*n++
			*out = append(*out, Element{
				ID:    fmt.Sprintf("e%d", *n),
				Role:  "iframe",
				Name:  frameURL,
				Frame: CrossOriginFrame,
			})
		}
		s.walkFrames(ctx, fr.ChildFrames, mainURL, m, seen, n, out)
	}
}

// isSameOriginURL 比较 scheme + host（跨域 iframe 不允许读内容）。
// about:blank / srcdoc 这类空文档帧视为同源（继承父页源）。
func isSameOriginURL(mainURL, frameURL string) bool {
	fu := strings.TrimSpace(frameURL)
	if fu == "" || fu == "about:blank" || strings.HasPrefix(fu, "about:") {
		return true
	}
	mu, err1 := url.Parse(mainURL)
	fu2, err2 := url.Parse(fu)
	if err1 != nil || err2 != nil || mu.Scheme == "" || fu2.Scheme == "" {
		return false
	}
	return strings.EqualFold(mu.Scheme, fu2.Scheme) && strings.EqualFold(mu.Host, fu2.Host)
}

// isVisible 问浏览器"这个元素可见吗"：checkVisibility 优先，老版本走样式兜底。
func (s *Session) isVisible(ctx context.Context, backendNodeID int) bool {
	var resolved struct {
		Object struct {
			ObjectID string `json:"objectId"`
		} `json:"object"`
	}
	if err := s.cdp.Call(ctx, s.pageSID, "DOM.resolveNode",
		map[string]any{"backendNodeId": backendNodeID}, &resolved); err != nil {
		return false
	}
	if resolved.Object.ObjectID == "" {
		return false
	}
	defer func() {
		_ = s.cdp.Call(ctx, s.pageSID, "Runtime.releaseObject",
			map[string]any{"objectId": resolved.Object.ObjectID}, nil)
	}()

	var out struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Runtime.callFunctionOn", map[string]any{
		"objectId": resolved.Object.ObjectID,
		"functionDeclaration": `function () {
			if (typeof this.checkVisibility === "function") {
				return this.checkVisibility({checkOpacity: true, checkVisibilityCSS: true});
			}
			const st = getComputedStyle(this);
			if (st.display === "none" || st.visibility === "hidden" || parseFloat(st.opacity) === 0) return false;
			const r = this.getBoundingClientRect();
			return r.width > 0 && r.height > 0;
		}`,
		"returnByValue": true,
	}, &out); err != nil {
		return false
	}
	return out.Result.Value
}
