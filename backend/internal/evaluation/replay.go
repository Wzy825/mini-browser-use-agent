package evaluation

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrReplayNotFound = errors.New("replay unavailable")

type Recording struct {
	Ref       string
	StartedAt time.Time
}

type ReplayPosition struct {
	RecordingRef string `json:"recording_ref"`
	OffsetMS     int64  `json:"offset_ms"`
}

// LocateReplay returns the position of a recorded step in its run's video.
func LocateReplay(runID string, stepNo int, events []StepEvent, recordings map[string]Recording) (ReplayPosition, error) {
	if strings.TrimSpace(runID) == "" || stepNo < 1 {
		return ReplayPosition{}, fmt.Errorf("run ID and a positive step number are required")
	}
	recording, ok := recordings[runID]
	if !ok || strings.TrimSpace(recording.Ref) == "" {
		return ReplayPosition{}, fmt.Errorf("no recording reference for run %q: %w", runID, ErrReplayNotFound)
	}
	if recording.StartedAt.IsZero() {
		return ReplayPosition{}, fmt.Errorf("missing recording start for run %q", runID)
	}

	for _, event := range events {
		if event.RunID != runID || event.StepNo != stepNo {
			continue
		}
		if event.OccurredAt.IsZero() {
			return ReplayPosition{}, fmt.Errorf("missing event time for run %q step %d", runID, stepNo)
		}
		if event.OccurredAt.Before(recording.StartedAt) {
			return ReplayPosition{}, fmt.Errorf("run %q step %d occurred before recording start", runID, stepNo)
		}
		return ReplayPosition{
			RecordingRef: recording.Ref,
			OffsetMS:     event.OccurredAt.Sub(recording.StartedAt).Milliseconds(),
		}, nil
	}
	return ReplayPosition{}, fmt.Errorf("step %d not found in run %q: %w", stepNo, runID, ErrReplayNotFound)
}
