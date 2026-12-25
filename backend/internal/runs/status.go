package runs

import (
	"fmt"

	"minibrowser/backend/internal/agent"
)

func ToRunStatus(status agent.ExecuteStatus) (RunStatus, error) {
	switch status {
	case agent.ExecuteStatusCompleted:
		return RunStatusSucceeded, nil

	case agent.ExecuteStatusFailed:
		return RunStatusFailed, nil

	case agent.ExecuteStatusBlocked:
		return RunStatusBlocked, nil

	case agent.ExecuteStatusCanceled:
		return RunStatusCanceled, nil

	default:
		return "", fmt.Errorf("unknown execute status: %s", status)
	}
}
