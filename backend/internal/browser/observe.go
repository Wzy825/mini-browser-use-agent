package browser

import (
	"context"
	"fmt"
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
	Ignored          bool   `json:"ignored"`
	BackendDOMNodeID int    `json:"backendDOMNodeId"`
	FrameID          string `json:"frameId"`
	Value            struct {
		Value any `json:"value"`
	} `json:"value"`
	Role struct {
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

// Observe 读一页：只观察主帧 AX 树 → 可交互元素清单（带会话内编号 e1/e2…）。
// 编号会话内单调递增、跨两次不复用；旧编号由 act 判为 stale_element。
func (s *Session) Observe(ctx context.Context, stepNo int) (*PageSnapshot, error) {
	// ① 拿主帧 id（只用于把 AX 查询限定在主帧）
	var ft struct {
		FrameTree frameTreeNode `json:"frameTree"`
	}
	_ = s.cdp.Call(ctx, s.pageSID, "Page.getFrameTree", nil, &ft)
	mainFrameID := ft.FrameTree.Frame.ID

	// ② 主帧 AX 树：优先用 frameId 限定；不支持时退回整页树，下面再按节点 frameId 过滤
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
	s.noteURL(meta.Result.Value.URL)
	snap := &PageSnapshot{
		SessionID: s.ID,
		StepNo:    stepNo,
		URL:       meta.Result.Value.URL,
		Title:     meta.Result.Value.Title,
	}

	s.obsMu.Lock()
	n := s.elemSeq // 从上次编号继续，跨 observe 不复用
	s.obsMu.Unlock()

	// 只观察主帧：AX 节点自带 frameId 时，丢掉不属于主帧的节点
	nodes := tree.Nodes
	if mainFrameID != "" {
		mainNodes := make([]axNode, 0, len(nodes))
		for _, nd := range nodes {
			if nd.FrameID != "" && nd.FrameID != mainFrameID {
				continue
			}
			mainNodes = append(mainNodes, nd)
		}
		nodes = mainNodes
	}

	m := map[string]int{}
	seen := map[int]bool{}
	s.appendElements(ctx, nodes, m, seen, &n, &snap.Elements)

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
func (s *Session) appendElements(ctx context.Context, nodes []axNode,
	m map[string]int, seen map[int]bool, n *int, out *[]Element) {
	for _, node := range nodes {
		if node.Ignored || node.BackendDOMNodeID == 0 {
			continue
		}
		if seen[node.BackendDOMNodeID] {
			continue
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
		if v, ok := node.Value.Value.(string); ok {
			el.Value = v
		}
		*out = append(*out, el)
	}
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
