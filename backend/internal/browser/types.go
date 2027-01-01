// types.go 定义全部请求与响应结构及其 Validate / Normalize。字段名即契约，改字段必须同步 md。
package browser

import (
	"errors"
	"fmt"
	"net/url"
	"time"
)

// 建会话

type Viewport struct {
	W   int `json:"w"`
	H   int `json:"h"`
	DPR int `json:"dpr"` // 仅用于前端缩放，输入坐标不乘它
}

const (
	DefaultViewportW   = 1440
	DefaultViewportH   = 900
	DefaultViewportDPR = 1
)

func (v Viewport) WithDefaults() Viewport {
	if v.W <= 0 {
		v.W = DefaultViewportW
	}
	if v.H <= 0 {
		v.H = DefaultViewportH
	}
	if v.DPR <= 0 {
		v.DPR = DefaultViewportDPR
	}
	return v
}

func (v Viewport) Valid() error {
	if v.W <= 0 || v.H <= 0 {
		return fmt.Errorf("viewport 尺寸非法 %dx%d", v.W, v.H)
	}
	if v.DPR <= 0 {
		return fmt.Errorf("viewport dpr 非法 %d", v.DPR)
	}
	return nil
}

type CreateSessionReq struct {
	ClientRequestID string   `json:"client_request_id"` // 幂等键，同值返回同一台浏览器
	RunID           string   `json:"run_id,omitempty"`  // 独立浏览器页可不传，会话可跨 run
	ProjectID       string   `json:"project_id"`
	ProfileID       string   `json:"profile_id,omitempty"`
	TimeoutMinutes  int      `json:"timeout_minutes"`
	Viewport        Viewport `json:"viewport"`
	StartURL        string   `json:"start_url,omitempty"`
}

func (r CreateSessionReq) Normalized() CreateSessionReq {
	r.Viewport = r.Viewport.WithDefaults()
	return r
}

func (r CreateSessionReq) Validate() error {
	if r.ClientRequestID == "" {
		return fmt.Errorf("%s: client_request_id 必填（前端重试会多开 Chrome）", ErrInvalidInput)
	}
	if r.ProjectID == "" {
		return fmt.Errorf("%s: project_id 必填", ErrInvalidInput)
	}
	if r.TimeoutMinutes <= 0 {
		return fmt.Errorf("%s: timeout_minutes 必须为正", ErrInvalidInput)
	}
	if err := r.Viewport.WithDefaults().Valid(); err != nil {
		return fmt.Errorf("%s: %v", ErrInvalidInput, err)
	}
	if r.StartURL != "" {
		u, err := url.Parse(r.StartURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%s: start_url 必须是带主机名的 http/https 地址", ErrInvalidInput)
		}
	}
	return nil
}

type CreateSessionResp struct {
	SessionID   string `json:"session_id"`    // 不透明，不可从 run_id 反推
	Status      string `json:"status"`        // 恒为 starting
	PollAfterMS int    `json:"poll_after_ms"` // 前端按它轮询查会话
}

// 查会话
type PageRef struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}
type SessionStatus struct {
	SessionID    string       `json:"session_id"`
	Status       string       `json:"status"` // starting|running|stopped|failed
	ReadyAt      string       `json:"ready_at,omitempty"`
	TimeoutAt    string       `json:"timeout_at"`
	CDPURL       string       `json:"cdp_url,omitempty"` // 给自动化程序，前端不读
	PreviewURL   string       `json:"preview_url,omitempty"`
	Holder       string       `json:"holder,omitempty"` // agent / human:<userId>
	Page         *PageRef     `json:"page"`
	Viewport     Viewport     `json:"viewport"`
	StatusReason *ActionError `json:"status_reason,omitempty"` // failed 时必填
	ProfileSaved bool         `json:"profile_saved,omitempty"`
	ClosedAt     string       `json:"closed_at,omitempty"`
}

//  停会话

type StopSessionReq struct {
	Action string `json:"action"` // 固定 "stop"
}

// 停会话回执
type StopSessionResp struct {
	SessionID    string `json:"session_id"`
	Status       string `json:"status"`        // stopped
	ProfileSaved bool   `json:"profile_saved"` // 没落盘就别在上游说"复用没问题"
	ClosedAt     string `json:"closed_at"`
}

// 观察

type Element struct {
	ID       string `json:"id"` // backendNodeId 的会话内映射，跨两次观察不复用
	Role     string `json:"role"`
	Name     string `json:"name"`
	Value    string `json:"value,omitempty"`
	Checked  *bool  `json:"checked,omitempty"`
	Disabled bool   `json:"disabled"`
	Frame    string `json:"frame,omitempty"` // 同源写 url；跨域写 CrossOriginFrame
}

const CrossOriginFrame = "cross-origin(unreadable)"
const DefaultStaleAfterMS = 15000

type ObserveReq struct {
	RunID         string `json:"run_id"`
	StepNo        int    `json:"step_no"`
	IncludeFrames bool   `json:"include_frames,omitempty"`
}

func (r ObserveReq) Validate() error {
	if r.RunID == "" {
		return fmt.Errorf("%s: run_id 必填", ErrInvalidInput)
	}
	if r.StepNo < StepNoStart {
		return fmt.Errorf("%s: step_no 必须从 %d 开始", ErrInvalidInput, StepNoStart)
	}
	return nil
}

type PageSnapshot struct {
	SessionID    string       `json:"session_id"`
	StepNo       int          `json:"step_no"`
	URL          string       `json:"url"`
	Title        string       `json:"title"`
	Elements     []Element    `json:"elements"`
	StaleAfterMS int          `json:"stale_after_ms"` // 默认 DefaultStaleAfterMS
	ObservedAt   string       `json:"observed_at"`
	Error        *ActionError `json:"error,omitempty"` // 表达"读不到页面"，不是动作失败
}

// Normalize 只补默认值，不改业务语义。观察接口在返回前必须调一次。
func (p *PageSnapshot) Normalize(now time.Time) {
	if p.StaleAfterMS <= 0 {
		p.StaleAfterMS = DefaultStaleAfterMS
	}
	if p.ObservedAt == "" {
		p.ObservedAt = now.UTC().Format(time.RFC3339)
	}
	if p.Elements == nil {
		p.Elements = []Element{} // 空数组而不是 null，前端不用判空
	}
}

// 执行动作
type Action struct {
	Type      string `json:"type"`                 // click|type|scroll|key|open
	ElementID string `json:"element_id,omitempty"` // click/type/scroll 必填
	Text      string `json:"text,omitempty"`       // type 用
	URL       string `json:"url,omitempty"`        // open 用
	DeltaY    int    `json:"delta_y,omitempty"`    // scroll 用，>0 向下
	Key       string `json:"key,omitempty"`        // key 用
	TabID     string `json:"tab_id,omitempty"`     // focus_tab 用
}

func (a Action) Validate() error {
	switch a.Type {
	case ActionClick, ActionScroll:
		if a.ElementID == "" {
			return fmt.Errorf("%s: %s 需要 element_id", ErrInvalidInput, a.Type)
		}
	case ActionType:
		if a.ElementID == "" || a.Text == "" {
			return fmt.Errorf("%s: type 需要 element_id 和 text", ErrInvalidInput)
		}
	case ActionKey:
		if a.Key == "" {
			return fmt.Errorf("%s: key 需要 key 字段", ErrInvalidInput)
		}
	case ActionOpen:
		if a.URL == "" {
			return fmt.Errorf("%s: open 需要 url", ErrInvalidInput)
		}
	case ActionFocusTab:
		if a.TabID == "" {
			return fmt.Errorf("%s: focus_tab 需要 tab_id", ErrInvalidInput)
		}
	default:
		return fmt.Errorf("%s: 未知动作类型 %q", ErrInvalidInput, a.Type)
	}
	return nil
}

type ActReq struct {
	RunID  string `json:"run_id"`
	StepNo int    `json:"step_no"`
	Action Action `json:"action"`
}

func (r ActReq) Validate() error {
	if r.RunID == "" {
		return fmt.Errorf("%s: run_id 必填", ErrInvalidInput)
	}
	if r.StepNo < StepNoStart {
		return fmt.Errorf("%s: step_no 必须从 %d 开始", ErrInvalidInput, StepNoStart)
	}
	return r.Action.Validate()
}

type ArtifactRef struct {
	// Ref 必须可 GET，且与会话生命周期无关：会话关闭、超时回收后仍可访问
	Ref    string `json:"ref"`
	Type   string `json:"type"` // screenshot|download
	Size   int64  `json:"size"`
	Ts     string `json:"ts"` // UTC RFC3339
	StepNo int    `json:"step_no"`
}
type ActResp struct {
	RunID     string        `json:"run_id"`
	SessionID string        `json:"session_id"`
	StepNo    int           `json:"step_no"`
	Status    string        `json:"status"`           // ok|failed
	Change    string        `json:"change,omitempty"` // failed 时留空
	URL       string        `json:"url,omitempty"`    // 动作后
	Title     string        `json:"title,omitempty"`
	Observed  *PageSnapshot `json:"observed,omitempty"` // 带上省一次 observe，超时可为 null
	Artifacts []ArtifactRef `json:"artifacts,omitempty"`
	Error     *ActionError  `json:"error,omitempty"`
}

// Validate 把契约写成断言，接口层和单测都调它。
func (r ActResp) Validate() error {
	switch r.Status {
	case ActOK:
		switch r.Change {
		case ChangeNavigated, ChangeChanged, ChangeNoChange:
		default:
			return errors.New("browser: ok 的 change 必须是 navigated/changed/no_change")
		}
		if r.Error != nil {
			return errors.New("browser: ok 时不许带 error")
		}
	case ActFailed:
		if r.Change != "" {
			return errors.New("browser: failed 时 change 必须为空")
		}
		if r.Error == nil {
			return errors.New("browser: failed 必须带 error")
		}
	default:
		return errors.New("browser: invalid action status")
	}
	if r.StepNo < StepNoStart {
		return errors.New("browser: step_no 必须从 1 开始")
	}
	if r.Error != nil {
		if !KnownCode(r.Error.Code) {
			return fmt.Errorf("browser: 未登记的浏览器错误码 %q", r.Error.Code)
		}
		if r.Error.Code == ErrTargetCovered && r.Error.ObscuredBy == nil {
			return errors.New("browser: target_covered 必须带 obscured_by")
		}
		if r.Error.Retryable != Retryable(r.Error.Code) {
			return errors.New("browser: error.retryable 与表不一致")
		}
	}
	return nil
}

// 一步步骤事件

type StepEvent struct {
	RunID       string        `json:"run_id"`
	SessionID   string        `json:"session_id"`
	StepNo      int           `json:"step_no"`
	OccurredAt  string        `json:"occurred_at"`
	Action      string        `json:"action"`
	ElementID   string        `json:"element_id,omitempty"`
	Change      string        `json:"change"`
	Target      string        `json:"target,omitempty"`
	Status      string        `json:"status"`
	Observation string        `json:"observation,omitempty"`
	Error       *ActionError  `json:"error,omitempty"`
	Artifacts   []ArtifactRef `json:"artifacts,omitempty"`
	LeaseHolder string        `json:"lease_holder,omitempty"`
}

// ToStepEvent 一对一映射成统一事件。
// ActResp 不回显动作，必须由调用方把原 Action 传进来，不许从 change 反推。
// leaseHolder 传空时兜底为 agent：只有确实没人在接管的情况下才允许。
func (r ActResp) ToStepEvent(occurredAt time.Time, act Action, target, observation, leaseHolder string) (StepEvent, error) {
	if err := r.Validate(); err != nil {
		return StepEvent{}, err
	}
	switch act.Type {
	case ActionClick, ActionType, ActionScroll, ActionKey, ActionOpen:
	default:
		return StepEvent{}, fmt.Errorf("browser: ToStepEvent 需要合法 Action，收到 %q", act.Type)
	}
	if leaseHolder == "" {
		leaseHolder = HolderAgent
	}
	return StepEvent{
		RunID:       r.RunID,
		SessionID:   r.SessionID,
		StepNo:      r.StepNo,
		OccurredAt:  occurredAt.UTC().Format(time.RFC3339),
		Action:      act.Type,
		ElementID:   act.ElementID,
		Change:      r.Change,
		Target:      target,
		Status:      EventStatus(r.Status),
		Observation: observation,
		Error:       r.Error,
		Artifacts:   r.Artifacts,
		LeaseHolder: leaseHolder,
	}, nil
}
