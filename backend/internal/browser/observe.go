package browser

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// 可交互角色白名单（最小版；Q1 把召回率测完后再扩）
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

// Observe 读一页：AX 树 → 可交互元素清单（带会话内编号 e1/e2…）。
// 编号每次 observe 重排、跨两次不复用 —— 契约里就是这么写的。
func (s *Session) Observe(ctx context.Context, stepNo int) (*PageSnapshot, error) {
	var tree struct {
		Nodes []axNode `json:"nodes"`
	}
	if err := s.cdp.Call(ctx, s.pageSID, "Accessibility.getFullAXTree", nil, &tree); err != nil {
		return nil, err
	}

	// url + title 一次 evaluate 拿两个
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

	m := map[string]int{} // e1 → backendDOMNodeId
	n := 0
	for _, node := range tree.Nodes {
		if node.Ignored || node.BackendDOMNodeID == 0 {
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

		n++
		id := fmt.Sprintf("e%d", n)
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
		snap.Elements = append(snap.Elements, el)
	}
	snap.Normalize(time.Now())

	s.obsMu.Lock()
	s.elemByID = m
	s.obsMu.Unlock()
	s.Touch()
	return snap, nil
}
