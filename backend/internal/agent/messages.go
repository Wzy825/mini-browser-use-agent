package agent

import "time"

type AgentExecuteRequest struct {
	MessageID string 	`json:"message_id"`
	RunID     string 	`json:"run_id"`
	Goal      string 	`json:"goal"`
	StartURL  string    `json:"start_url"`
	Timestamp time.Time `json:"timestamp"`
}

type AgentExecuteResult struct {
	MessageID string		`json:"message_id"`
	RunID     string 		`json:"run_id"`
	Status    ExecuteStatus	`json:"status"`
	Result    string    	`json:"result"`
	Error 	  *string   	`json:"error"`
	Timestamp time.Time 	`json:"timestamp"`
}

type ExecuteStatus string

const (
    ExecuteStatusCompleted ExecuteStatus = "completed"
    ExecuteStatusFailed    ExecuteStatus = "failed"
    ExecuteStatusBlocked   ExecuteStatus = "blocked"
	ExecuteStatusRunning   ExecuteStatus = "running"
)