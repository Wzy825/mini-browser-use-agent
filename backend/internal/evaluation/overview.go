package evaluation

import (
	"sort"
	"strings"
	"time"
)

// ActiveWait 只返回仍可恢复的 blocked 等待。写入最终结果会清除 run_waits。
func (c TitleCase) ActiveWait() string {
	if c.Status == "blocked" && c.WaitReason != nil && (*c.WaitReason == "human" || *c.WaitReason == "approval") {
		return *c.WaitReason
	}
	return ""
}

// UnavailableReason 与单次评测接口共用，空串表示可以判定。
func (c TitleCase) UnavailableReason() string {
	switch {
	case c.Status != "succeeded" && c.Status != "failed":
		return "当前状态暂不能评测"
	case strings.TrimSpace(c.Expected) == "":
		return "创建任务时未设置预期标题 expectedTitle"
	case c.Status == "succeeded" && strings.TrimSpace(c.Actual) == "":
		return "没有可核对的页面标题"
	}
	return ""
}

// HistoryItem 只包含列表所需信息，截图、错误原文和标题留在单条详情中。
type HistoryItem struct {
	RunID      string     `json:"run_id"`
	Goal       string     `json:"goal,omitempty"`
	CreatedAt  *time.Time `json:"created_at,omitempty"`
	Status     string     `json:"status"`
	WaitReason string     `json:"wait_reason,omitempty"`
	Passed     *bool      `json:"passed"`
	DurationMS *int64     `json:"duration_ms"`
	Category   string     `json:"category,omitempty"`
}

func (c TitleCase) HistoryItem(last StepEvent) HistoryItem {
	item := HistoryItem{RunID: c.RunID, Status: c.Status, WaitReason: c.ActiveWait()}
	if item.WaitReason != "" {
		return item
	}
	if c.UnavailableReason() == "" {
		passed := c.passed()
		item.Passed = &passed
		if c.Status == "succeeded" && !passed {
			item.Category = "标题不符"
		}
	}
	switch c.Status {
	case "blocked":
		item.Category = "执行受阻"
	case "failed":
		item.Category = "其他执行失败"
		if last.RunID == c.RunID && last.Status == "failed" && last.Error != nil {
			item.Category = classifyError(last.Action, last.Error.Code)
		}
	}
	return item
}

func classifyError(action, code string) string {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "click_timeout":
		return "点击超时"
	case "timeout", "action_timeout":
		if action == "click" {
			return "点击超时"
		}
		return "操作超时"
	case "nav_timeout", "page_timeout":
		return "页面加载超时"
	case "not_found", "element_not_found":
		return "元素未找到"
	case "stale_element":
		return "元素已失效"
	case "target_hidden", "target_covered", "disabled":
		return "元素不可操作"
	case "navigation_failed", "nav_dns", "nav_tls", "nav_waf", "nav_login_required":
		return "页面访问失败"
	case "session_not_found", "session_not_ready", "cdp_disconnected":
		return "会话异常"
	default:
		return "其他执行失败"
	}
}

type Overview struct {
	Items      []HistoryItem  `json:"items"`
	Finished   int            `json:"finished"`
	Succeeded  int            `json:"succeeded"`
	Evaluated  int            `json:"evaluated"`
	Passed     int            `json:"passed"`
	Timed      int            `json:"timed"`
	AverageMS  *float64       `json:"average_ms"`
	Categories map[string]int `json:"categories"`
}

func Summarize(items []HistoryItem) Overview {
	o := Overview{Items: items, Categories: make(map[string]int)}
	var sum float64
	for _, item := range items {
		if item.WaitReason != "" {
			continue
		}
		switch item.Status {
		case "succeeded", "failed", "blocked":
			o.Finished++
		default:
			continue
		}
		if item.Status == "succeeded" {
			o.Succeeded++
		}
		if item.Passed != nil {
			o.Evaluated++
			if *item.Passed {
				o.Passed++
			}
		}
		if item.DurationMS != nil {
			o.Timed++
			sum += float64(*item.DurationMS)
		}
		if item.Category != "" {
			o.Categories[item.Category]++
		}
	}
	if o.Timed > 0 {
		avg := sum / float64(o.Timed)
		o.AverageMS = &avg
	}
	return o
}

// 内存模式没有任务创建时间与领取时间，不用步骤时间代替。
func (s *RunStore) HistoryItems() []HistoryItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	items := make([]HistoryItem, 0, len(s.runs))
	for _, r := range s.runs {
		var last StepEvent
		for _, step := range r.steps {
			if step.StepNo > last.StepNo {
				last = step
			}
		}
		items = append(items, r.result.HistoryItem(last))
	}
	sort.Slice(items, func(i, j int) bool { return items[i].RunID < items[j].RunID })
	return items
}
