package evaluation

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
)

// RunStore 由执行模块和 HTTP 服务共享。零值可用，运行编号在存储内唯一。
type RunStore struct {
	mu             sync.RWMutex
	runs           map[string]*runRecord
	nextArtifactID uint64
}

type runRecord struct {
	sessionID string
	result    TitleCase
	steps     map[int]StepEvent
	artifacts []Artifact
	recording Recording
}

// RunSnapshot 是同一时刻的运行副本，步骤按步号升序排列。
type RunSnapshot struct {
	TitleCase
	Failure   string
	Steps     []StepEvent
	Artifacts []Artifact
	Recording Recording
}

// Start 在会话就绪后登记运行。普通任务可省略预期标题。
func (s *RunStore) Start(runID, sessionID, expected string) error {
	if strings.TrimSpace(runID) == "" || strings.TrimSpace(sessionID) == "" {
		return fmt.Errorf("run ID and session ID are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs[runID] != nil {
		return fmt.Errorf("run %q already exists", runID)
	}
	if s.runs == nil {
		s.runs = make(map[string]*runRecord)
	}
	s.runs[runID] = &runRecord{
		sessionID: sessionID,
		result:    TitleCase{RunID: runID, Expected: expected, Status: "running"},
		steps:     make(map[int]StepEvent),
	}
	return nil
}

func copyEvent(event StepEvent) StepEvent {
	if event.Error != nil {
		detail := *event.Error
		event.Error = &detail
	}
	return event
}

func (s *RunStore) AppendStep(event StepEvent) error {
	if event.Status != "succeeded" && event.Status != "failed" {
		return fmt.Errorf("invalid step status %q", event.Status)
	}
	if event.StepNo < 1 || event.StepNo > math.MaxInt32 || event.OccurredAt.IsZero() ||
		strings.TrimSpace(event.Action) == "" {
		return fmt.Errorf("a valid step number, time and action are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.runs[event.RunID]
	if run == nil || run.sessionID != event.SessionID {
		return fmt.Errorf("run %q not found in session %q", event.RunID, event.SessionID)
	}
	if run.result.Status != "running" {
		return fmt.Errorf("run %q already finished", event.RunID)
	}
	if _, exists := run.steps[event.StepNo]; exists {
		return fmt.Errorf("duplicate step %d in run %q", event.StepNo, event.RunID)
	}
	run.steps[event.StepNo] = copyEvent(event)
	return nil
}

// Finish 固定最终结果。截图、下载和录像可能在执行结束后才就绪。
func (s *RunStore) Finish(runID, status, actual string) error {
	if status != "succeeded" && status != "failed" {
		return fmt.Errorf("invalid final status %q", status)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.runs[runID]
	if run == nil {
		return fmt.Errorf("unknown run %q", runID)
	}
	if run.result.Status != "running" {
		return fmt.Errorf("run %q already finished", runID)
	}
	run.result.Status, run.result.Actual = status, actual
	return nil
}

func (s *RunStore) RegisterArtifact(input ArtifactInput) (string, error) {
	// 运行不会被删除或替换，在锁外检查文件，避免阻塞其他运行。
	s.mu.RLock()
	run := s.runs[input.RunID]
	s.mu.RUnlock()
	if run == nil || run.sessionID != input.SessionID {
		return "", fmt.Errorf("run %q not found in session %q", input.RunID, input.SessionID)
	}
	if err := validateArtifact(input); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if input.StepNo != 0 {
		if _, ok := run.steps[input.StepNo]; !ok {
			return "", fmt.Errorf("unknown step %d in run %q", input.StepNo, input.RunID)
		}
	}
	s.nextArtifactID++
	id := fmt.Sprintf("artifact_%d", s.nextArtifactID)
	run.artifacts = append(run.artifacts, Artifact{ID: id, ArtifactInput: input})
	return id, nil
}

func (s *RunStore) RegisterRecording(runID, sessionID string, recording Recording) error {
	if strings.TrimSpace(recording.Ref) == "" || recording.StartedAt.IsZero() {
		return fmt.Errorf("recording reference and start time are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.runs[runID]
	if run == nil || run.sessionID != sessionID {
		return fmt.Errorf("run %q not found in session %q", runID, sessionID)
	}
	if run.recording.Ref != "" {
		return fmt.Errorf("recording already registered for run %q", runID)
	}
	run.recording = recording
	return nil
}

func (s *RunStore) Snapshot(runID string) (RunSnapshot, bool) {
	s.mu.RLock()
	run := s.runs[runID]
	if run == nil {
		s.mu.RUnlock()
		return RunSnapshot{}, false
	}
	snapshot := RunSnapshot{
		TitleCase: run.result,
		Recording: run.recording,
		Steps:     make([]StepEvent, 0, len(run.steps)),
		Artifacts: append([]Artifact{}, run.artifacts...),
	}
	for _, step := range run.steps {
		snapshot.Steps = append(snapshot.Steps, copyEvent(step))
	}
	s.mu.RUnlock()
	sort.Slice(snapshot.Steps, func(i, j int) bool {
		return snapshot.Steps[i].StepNo < snapshot.Steps[j].StepNo
	})
	return snapshot, true
}
