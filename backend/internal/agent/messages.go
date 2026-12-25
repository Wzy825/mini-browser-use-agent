package agent

import "time"

type AgentExecuteRequest struct {
	ProfileID        string    `json:"profile_id,omitempty"`
	MessageID        string    `json:"message_id"`
	RunID            string    `json:"run_id"`
	ConfirmSensitive bool      `json:"confirm_sensitive,omitempty"`
	Goal             string    `json:"goal"`
	StartURL         string    `json:"start_url"`
	Timestamp        time.Time `json:"timestamp"`
}

type AgentExecuteResult struct {
	MessageID string        `json:"message_id"`
	RunID     string        `json:"run_id"`
	Status    ExecuteStatus `json:"status"`
	Result    string        `json:"result"`
	Error     *string       `json:"error"`
	Timestamp time.Time     `json:"timestamp"`
}

type ExecuteStatus string

const (
	ExecuteStatusCompleted ExecuteStatus = "completed"
	ExecuteStatusCanceled  ExecuteStatus = "canceled"
	ExecuteStatusFailed    ExecuteStatus = "failed"
	ExecuteStatusBlocked   ExecuteStatus = "blocked"
	ExecuteStatusRunning   ExecuteStatus = "running"
)

type ControlAction string

const (
	ControlActionPause    ControlAction = "pause"
	ControlActionResume   ControlAction = "resume"
	ControlActionStop     ControlAction = "stop"
	ControlActionTakeover ControlAction = "takeover"
	ControlActionRelease  ControlAction = "release"
	ControlActionApprove  ControlAction = "approve"
	ControlActionReject   ControlAction = "reject"
)

type AgentControlRequest struct {
	MessageID  string        `json:"message_id"`
	RunID      string        `json:"run_id"`
	Action     ControlAction `json:"action"`
	ApprovalID *string       `json:"approval_id,omitempty"`
	Reason     *string       `json:"reason,omitempty"`
	Timestamp  time.Time     `json:"timestamp"`
}

type ControlEventType string

const (
	ControlEventPaused           ControlEventType = "paused"
	ControlEventResumed          ControlEventType = "resumed"
	ControlEventStopped          ControlEventType = "stopped"
	ControlEventWaitHuman        ControlEventType = "wait_human"
	ControlEventApprovalRequired ControlEventType = "approval_required"
	ControlEventRejected         ControlEventType = "control_rejected"
)

type AgentControlEvent struct {
	MessageType string           `json:"message_type"`
	MessageID   string           `json:"message_id"`
	RunID       string           `json:"run_id"`
	Event       ControlEventType `json:"event"`
	RequestID   *string          `json:"request_id,omitempty"`
	ApprovalID  *string          `json:"approval_id,omitempty"`
	Action      string           `json:"action,omitempty"`
	Description *string          `json:"description,omitempty"`
	Reason      *string          `json:"reason,omitempty"`
	Timestamp   time.Time        `json:"timestamp"`
}
