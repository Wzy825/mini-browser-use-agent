package evaluation

import (
	"sort"
	"time"
)

type StepEvent struct {
	RunID       string     `json:"run_id"`
	SessionID   string     `json:"session_id"`
	StepNo      int        `json:"step_no"`
	OccurredAt  time.Time  `json:"occurred_at"`
	Action      string     `json:"action"`
	ElementID   string     `json:"element_id,omitempty"`
	Change      string     `json:"change"`
	Target      string     `json:"target,omitempty"`
	Status      string     `json:"status"`
	Observation string     `json:"observation,omitempty"`
	Error       *StepError `json:"error,omitempty"`
}

type StepError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

// StepsForRun returns a run's recorded steps in ascending step order.
func StepsForRun(events []StepEvent, runID string) []StepEvent {
	steps := make([]StepEvent, 0)
	for _, event := range events {
		if event.RunID == runID {
			steps = append(steps, event)
		}
	}

	sort.Slice(steps, func(i, j int) bool {
		return steps[i].StepNo < steps[j].StepNo
	})
	return steps
}
