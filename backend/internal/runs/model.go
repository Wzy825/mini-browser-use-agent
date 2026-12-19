package runs

import (
	"time"

	"minibrowser/backend/internal/evaluation"
)

type RunStatus string

const (
	RunStatusPending   RunStatus = "pending"
	RunStatusRunning   RunStatus = "running"
	RunStatusPaused    RunStatus = "paused"
	RunStatusSucceeded RunStatus = "succeeded"
	RunStatusFailed    RunStatus = "failed"
	RunStatusBlocked   RunStatus = "blocked"
)

type Run struct {
	ExpectedTitle string    `json:"-"`
	RunID         string    `json:"runId"`
	Goal          string    `json:"-"`
	StartURL      string    `json:"-"`
	Status        RunStatus `json:"status"`
	Session       *Session  `json:"session"`
	Steps         []Step    `json:"steps"`
	Result        any       `json:"result,omitempty"`
	Error         *RunError `json:"error,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

type Session struct {
	SessionID  string `json:"sessionId"`
	Status     string `json:"status"`
	PreviewURL string `json:"previewUrl,omitempty"`
}

type Step struct {
	Change     string                `json:"-"`
	ElementID  string                `json:"-"`
	Error      *evaluation.StepError `json:"error,omitempty"`
	Step       int                   `json:"step"`
	OccurredAt time.Time             `json:"occurredAt"`
	Action     string                `json:"action"`
	Status     string                `json:"status"`
	Summary    string                `json:"summary,omitempty"`
}

type RunError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type CreateRunResponse struct {
	RunID  string    `json:"runId"`
	Status RunStatus `json:"status"`
}

type CreateRunRequest struct {
	ExpectedTitle string `json:"expectedTitle,omitempty"`
	Goal          string `json:"goal"`
	StartURL      string `json:"startUrl"`
}

type GetRunResponse struct {
	RunID   string    `json:"runId"`
	Status  RunStatus `json:"status"`
	Session *Session  `json:"session"`
	Steps   []Step    `json:"steps"`
	Result  any       `json:"result,omitempty"`
	Error   *RunError `json:"error,omitempty"`
}

type RunListItem struct {
	RunID     string    `json:"runId"`
	Goal      string    `json:"goal"`
	StartURL  string    `json:"startUrl"`
	Status    RunStatus `json:"status"`
	CreatedAt time.Time `json:"createdAt"`
}

type ListRunsResponse struct {
	Total int           `json:"total"`
	Items []RunListItem `json:"items"`
}
