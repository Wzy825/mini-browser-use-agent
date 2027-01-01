package browser

import (
	"log"
)

// 常量块（状态，变化，动作，控制方）
// 会话状态
const (
	SessionStarting = "starting"
	SessionRunning  = "running"
	SessionStopped  = "stopped"
	SessionFailed   = "failed"
)

// 动作执行
const (
	ActOK     = "ok"
	ActFailed = "failed"
)

// 事件的状态
const (
	EventSucceeded = "succeeded"
	EventFailed    = "failed"
)

// EventStatus 把回执的 ok/failed 映射成评测事件的 succeeded/failed。
func EventStatus(actStatus string) string {
	if actStatus == ActOK {
		return EventSucceeded
	}
	return EventFailed
}

// 页面变化
const (
	ChangeNavigated = "navigated"
	ChangeChanged   = "changed"
	ChangeNoChange  = "no_change"
)

// 动作类型
const (
	ActionClick    = "click"
	ActionType     = "type"
	ActionScroll   = "scroll"
	ActionKey      = "key"
	ActionOpen     = "open"
	ActionFocusTab = "focus_tab"
)

// 动作是由人还是agent
const (
	HolderAgent       = "agent"
	HolderHumanPrefix = "human:"
)

func HumanHolder(userID string) string {
	return HolderHumanPrefix + userID
}

const StepNoStart = 1

// 浏览器码表
const (
	// 元素的处理
	ErrStaleElement  = "stale_element"
	ErrNotFound      = "not_found"
	ErrTargetHidden  = "target_hidden"
	ErrTargetCovered = "target_covered"
	ErrDisabled      = "disabled"
	// 动作超时，导航失败
	ErrTimeout          = "timeout"
	ErrNavigationFailed = "navigation_failed"
	// 区分站点问题还是我们问题
	ErrNavDNS           = "nav_dns"
	ErrNavTLS           = "nav_tls"
	ErrNavTimeout       = "nav_timeout"
	ErrNavWAF           = "nav_waf"
	ErrNavLoginRequired = "nav_login_required"
	// 会话
	ErrSessionNotFound = "session_not_found"
	ErrSessionNotReady = "session_not_ready"
	ErrCDPDisconnected = "cdp_disconnected"
	ErrBackpressure    = "backpressure"
	ErrLeaseHeld       = "lease_held"
)

// 任务层与网关层
const (
	ErrRunNotFound         = "RUN_NOT_FOUND"         // 404，任务层
	ErrInvalidRunState     = "INVALID_RUN_STATE"     // 409，任务层
	ErrInvalidInput        = "INVALID_INPUT"         // 400，任务层（浏览器侧 400 也复用它）
	ErrUnauthorized        = "UNAUTHORIZED"          // 401，网关层
	ErrBrowserStartTimeout = "BROWSER_START_TIMEOUT" // 任务层，浏览器侧用 session_not_ready 表达
)

// 清单，表，钩子，自检
var allErrorCodes = []string{
	ErrStaleElement, ErrNotFound, ErrTargetHidden, ErrTargetCovered, ErrDisabled,
	ErrTimeout, ErrNavigationFailed,
	ErrNavDNS, ErrNavTLS, ErrNavTimeout, ErrNavWAF, ErrNavLoginRequired,
	ErrSessionNotFound, ErrSessionNotReady, ErrCDPDisconnected, ErrBackpressure,
	ErrTabNotFound, ErrTabClosed, ErrTabLimitExceeded,
	ErrProfileNotFound, ErrProfileInUse, ErrProfileAmbiguous, ErrProfileNameInvalid,
	ErrRecordingUnavailable,
	ErrSessionNotFound, ErrSessionNotReady, ErrCDPDisconnected, ErrBackpressure, ErrLeaseHeld,
}
var retryable = map[string]bool{
	ErrStaleElement:     true,
	ErrNotFound:         true,
	ErrTargetHidden:     false,
	ErrTargetCovered:    false,
	ErrDisabled:         false,
	ErrTimeout:          true,
	ErrNavigationFailed: true,

	ErrNavDNS:           false,
	ErrNavTLS:           false,
	ErrNavTimeout:       true,
	ErrNavWAF:           false,
	ErrNavLoginRequired: false,

	ErrSessionNotFound: false,
	ErrSessionNotReady: true,
	ErrCDPDisconnected: true,
	ErrBackpressure:    true,

	ErrTabNotFound:          true,  // 重读 tabs 后重试
	ErrTabClosed:            false, // 关了就是关了
	ErrTabLimitExceeded:     false, // 要先关一个
	ErrProfileNotFound:      false,
	ErrProfileInUse:         true,  // 等会话结束再试
	ErrProfileAmbiguous:     false, // 必须人工传 id
	ErrProfileNameInvalid:   false,
	ErrRecordingUnavailable: false,
	ErrLeaseHeld:            true,
}
var MissingCodeHook = func(code string) {
	log.Printf("ERROR: error code %q missing from retryable table", code)
}

// 入口
func Retryable(code string) bool {
	v, ok := retryable[code]
	if !ok {
		MissingCodeHook(code)
	}
	return v
}

// KnownCode 判断码是否在浏览器码表内（不在就是未登记码）。
func KnownCode(code string) bool {
	_, ok := retryable[code]
	return ok
}
func init() {
	// 清单有但是表没有
	for _, code := range allErrorCodes {
		if _, ok := retryable[code]; !ok {
			panic("browser: retryable table missing error code: " + code)
		}
	}
	// 表有但是清单没有
	for code := range retryable {
		found := false
		for _, c := range allErrorCodes {
			if c == code {
				found = true
				break
			}
		}
		if !found {
			panic("browser: retryable table has orphan code: " + code)
		}
	}
}
