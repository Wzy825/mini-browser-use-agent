package browser

import (
	"encoding/json"
	"net/http"
)

// 请求级错误体
type ErrorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
	RunID     string `json:"run_id,omitempty"`
	SessionID string `json:"session_id,omitempty"`
	StepNo    *int   `json:"step_no,omitempty"`
}
type ErrorResp struct {
	Error ErrorDetail `json:"error"`
}

func NewErrorResp(code, message, runID, sessionID string, stepNo *int) ErrorResp {
	return ErrorResp{Error: ErrorDetail{
		Code: code, Message: message, Retryable: Retryable(code),
		RunID: runID, SessionID: sessionID, StepNo: stepNo,
	}}
}
func WriteError(w http.ResponseWriter, code, message, runID, sessionID string, stepNo *int) {
	WriteJSON(w, HTTPStatus(code), NewErrorResp(code, message, runID, sessionID, stepNo))
}

// WriteJSON 是 JSON 响应的唯一出口。
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// HTTPStatus 只用这几个，其余全部 200（动作失败也是 200）。
func HTTPStatus(code string) int {
	switch code {
	case ErrInvalidInput:
		return http.StatusBadRequest
	case ErrUnauthorized:
		return http.StatusUnauthorized
	case ErrSessionNotFound, ErrRunNotFound:
		return http.StatusNotFound
	case ErrInvalidRunState:
		return http.StatusConflict
	default:
		return http.StatusOK
	}
}

// 动作级错误体
// 挡住的
type ElementRef struct {
	ID   string `json:"id"`
	Role string `json:"role"`
	Name string `json:"name"`
}

// 动作
type ActionError struct {
	Code       string      `json:"code"`
	Message    string      `json:"message"`
	Retryable  bool        `json:"retryable"`
	ObscuredBy *ElementRef `json:"obscured_by,omitempty"`
}

func NewActionError(code, message string) *ActionError {
	return &ActionError{Code: code, Message: message, Retryable: Retryable(code)}
}

func NewCoveredError(message string, by ElementRef) *ActionError {
	e := NewActionError(ErrTargetCovered, message)
	e.ObscuredBy = &by
	return e
}
