package evaluation

import (
	"strings"
	"testing"
	"time"
)

func TestLocateReplay(t *testing.T) {
	start := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	recordings := map[string]Recording{
		"run_ok":       {Ref: "ok.mp4", StartedAt: start},
		"run_failed":   {Ref: "failed.mp4", StartedAt: start.Add(time.Minute)},
		"run_no_start": {Ref: "unknown-start.mp4"},
	}
	events := []StepEvent{
		{RunID: "run_ok", SessionID: "session_001", StepNo: 2, OccurredAt: start},
		{RunID: "run_failed", SessionID: "session_001", StepNo: 1, OccurredAt: start.Add(time.Minute)},
		{RunID: "run_failed", SessionID: "session_001", StepNo: 2, Status: "failed",
			OccurredAt: start.Add(time.Minute + 12250*time.Millisecond)},
		{RunID: "run_ok", StepNo: 1, OccurredAt: start.Add(-time.Second)},
		{RunID: "run_no_start", StepNo: 1, OccurredAt: start},
		{RunID: "run_ok", StepNo: 3},
	}

	tests := []struct {
		name    string
		runID   string
		stepNo  int
		want    ReplayPosition
		wantErr string
	}{
		{"failed_step", "run_failed", 2, ReplayPosition{"failed.mp4", 12250}, ""},
		{"at_start", "run_ok", 2, ReplayPosition{"ok.mp4", 0}, ""},
		{"other_run_only", "run_failed", 3, ReplayPosition{}, "step 3 not found"},
		{"missing_recording", "run_missing", 1, ReplayPosition{}, "no recording"},
		{"missing_start", "run_no_start", 1, ReplayPosition{}, "missing recording start"},
		{"missing_step_time", "run_ok", 3, ReplayPosition{}, "missing event time"},
		{"before_start", "run_ok", 1, ReplayPosition{}, "before recording start"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := LocateReplay(tt.runID, tt.stepNo, events, recordings)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("want error containing %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got %+v, err=%v, want %+v", got, err, tt.want)
			}
		})
	}
}
