package evaluation

import (
	"reflect"
	"testing"
	"time"
)

func TestStepsForRun(t *testing.T) {
	at := time.Date(2026, time.December, 6, 10, 0, 0, 0, time.UTC)
	input := []StepEvent{
		{RunID: "run_ok", SessionID: "session_001", StepNo: 2, OccurredAt: at.Add(12 * time.Second), Action: "click",
			ElementID: "204", Target: "查看详情", Change: "navigated",
			Status: "succeeded", Observation: "标题变为销售概览"},
		{RunID: "run_failed", SessionID: "session_001", StepNo: 2, OccurredAt: at.Add(15 * time.Second), Action: "click",
			ElementID: "204", Target: "查看详情",
			Status: "failed", Error: &StepError{Code: "ACTION_TIMEOUT", Message: "点击超时", Retryable: true}},
		{RunID: "run_ok", SessionID: "session_001", StepNo: 1, OccurredAt: at, Action: "open",
			Change: "navigated", Status: "succeeded", Observation: "已打开测试页"},
		{RunID: "run_failed", SessionID: "session_001", StepNo: 1, OccurredAt: at, Action: "open",
			Change: "navigated", Status: "succeeded", Observation: "已打开测试页"},
	}

	tests := []struct {
		runID     string
		wantSteps []int
	}{
		{"run_ok", []int{1, 2}},
		{"run_failed", []int{1, 2}},
		{"run_missing", []int{}},
	}

	for _, tt := range tests {
		t.Run(tt.runID, func(t *testing.T) {
			steps := StepsForRun(input, tt.runID)
			if steps == nil {
				t.Fatal("want an empty slice for a run with no steps")
			}

			stepNos := make([]int, 0, len(steps))
			for _, step := range steps {
				if step.RunID != tt.runID {
					t.Fatalf("got step from run %q, want %q", step.RunID, tt.runID)
				}
				stepNos = append(stepNos, step.StepNo)
			}
			if !reflect.DeepEqual(stepNos, tt.wantSteps) {
				t.Fatalf("got step numbers %v, want %v", stepNos, tt.wantSteps)
			}

			switch tt.runID {
			case "run_ok":
				last := steps[1]
				if last.Status != "succeeded" || last.Observation != "标题变为销售概览" || last.Error != nil {
					t.Fatalf("unexpected successful step: %+v", last)
				}
			case "run_failed":
				last := steps[1]
				want := StepError{Code: "ACTION_TIMEOUT", Message: "点击超时", Retryable: true}
				if last.Status != "failed" || last.Error == nil || *last.Error != want {
					t.Fatalf("got status %q and error %+v, want failed and %+v", last.Status, last.Error, want)
				}
			}
		})
	}
}
