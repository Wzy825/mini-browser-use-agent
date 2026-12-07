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

// 页面变化
const (
	ChangeNavigated = "navigated"
	ChangeChanged   = "changed"
	ChangeNoChange  = "no_change"
)

// 动作类型
const (
	ActionClick  = "click"
	ActionType   = "type"
	ActionScroll = "scroll"
	ActionKey    = "key"
	ActionOpen   = "open"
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
