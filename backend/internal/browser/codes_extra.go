package browser

// 本轮新增错误码：tab / Profile / 录像。
const (
	// tab（新窗口）
	ErrTabNotFound      = "tab_not_found"      // 编号不存在：重读 tabs 拿新号再试
	ErrTabClosed        = "tab_closed"         // 目标 tab 已被关掉
	ErrTabLimitExceeded = "tab_limit_exceeded" // 超过上限，必须先关一个

	// Profile
	ErrProfileNotFound    = "profile_not_found"
	ErrProfileInUse       = "profile_in_use"    // 会话在用，先停会话
	ErrProfileAmbiguous   = "profile_ambiguous" // 同名多条，必须传 id
	ErrProfileNameInvalid = "profile_name_invalid"

	// 录像
	ErrRecordingUnavailable = "recording_unavailable" // 本期占位：没有录像可给
)

type CodeError struct {
	Code    string
	Message string
}

func (e *CodeError) Error() string { return e.Code + ": " + e.Message }

func NewCodeError(code, message string) *CodeError {
	return &CodeError{Code: code, Message: message}
}
