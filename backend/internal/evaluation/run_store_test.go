package evaluation

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestRunStoreLifecycle(t *testing.T) {
	var s RunStore
	now := time.Now()
	event := StepEvent{RunID: "r", SessionID: "s", StepNo: 2, OccurredAt: now,
		Action: "click", Status: "failed", Error: &StepError{Code: "TIMEOUT"}}
	if s.Start(" ", "s", "") == nil || s.Start("r", "", "") == nil || s.AppendStep(event) == nil ||
		s.Finish("r", "failed", "") == nil {
		t.Fatal("invalid IDs or unknown run accepted")
	}
	if err := s.Start("r", "s", "title"); err != nil {
		t.Fatal(err)
	}
	if s.Start("r", "other", "replacement") == nil || s.Finish("r", "pending", "") == nil {
		t.Fatal("accepted duplicate run or invalid status")
	}
	for name, change := range map[string]func(*StepEvent){
		"session": func(e *StepEvent) { e.SessionID = "wrong" },
		"step":    func(e *StepEvent) { e.StepNo = 0 },
		"time":    func(e *StepEvent) { e.OccurredAt = time.Time{} },
		"action":  func(e *StepEvent) { e.Action = "" },
		"status":  func(e *StepEvent) { e.Status = "running" },
	} {
		bad := event
		change(&bad)
		if s.AppendStep(bad) == nil {
			t.Errorf("accepted bad %s", name)
		}
	}
	if err := s.AppendStep(event); err != nil {
		t.Fatal(err)
	}
	event.Error.Code = "changed"
	if s.AppendStep(event) == nil {
		t.Fatal("accepted duplicate step")
	}
	event.StepNo = 1
	event.Error = nil
	event.Status = "succeeded"
	if err := s.AppendStep(event); err != nil {
		t.Fatal(err)
	}
	first, ok := s.Snapshot("r")
	if !ok || first.Expected != "title" || first.Status != "running" || len(first.Steps) != 2 ||
		first.Steps[0].StepNo != 1 || first.Steps[1].Error == nil || first.Steps[1].Error.Code != "TIMEOUT" {
		t.Fatalf("snapshot: %+v", first)
	}
	first.Steps[1].Error.Code = "changed"
	first.Steps[0].Action = "changed"
	if err := s.Finish("r", "failed", "partial"); err != nil {
		t.Fatal(err)
	}
	event.StepNo = 3
	if s.Finish("r", "succeeded", "title") == nil || s.AppendStep(event) == nil {
		t.Fatal("accepted mutation after finish")
	}
	final, _ := s.Snapshot("r")
	if final.Status != "failed" || final.Actual != "partial" || len(final.Steps) != 2 ||
		final.Steps[0].Action != "click" || final.Steps[1].Error.Code != "TIMEOUT" {
		t.Fatalf("final: %+v", final)
	}
}

func TestRunStoreEvidence(t *testing.T) {
	var s RunStore
	if err := s.Start("r", "s", ""); err != nil {
		t.Fatal(err)
	}
	rec := Recording{Ref: "r.mp4", StartedAt: time.Now()}
	if s.RegisterRecording("missing", "s", rec) == nil || s.RegisterRecording("r", "bad", rec) == nil ||
		s.RegisterRecording("r", "s", Recording{Ref: "r.mp4"}) == nil ||
		s.RegisterRecording("r", "s", Recording{StartedAt: rec.StartedAt}) == nil {
		t.Fatal("invalid recording accepted")
	}
	if err := s.RegisterRecording("r", "s", rec); err != nil {
		t.Fatal(err)
	}
	if s.RegisterRecording("r", "s", Recording{Ref: "new.mp4", StartedAt: rec.StartedAt}) == nil {
		t.Fatal("recording overwritten")
	}
	path := filepath.Join(t.TempDir(), "file.csv")
	input := ArtifactInput{RunID: "r", SessionID: "s", Kind: ArtifactDownload, Path: path}
	if _, err := s.RegisterArtifact(input); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file: %v", err)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	input.SessionID = "other"
	if _, err := s.RegisterArtifact(input); err == nil {
		t.Fatal("accepted another session")
	}
	input.SessionID = "s"
	input.StepNo = 1
	if _, err := s.RegisterArtifact(input); err == nil {
		t.Fatal("accepted nonexistent step")
	}
	input.StepNo = 0
	id, err := s.RegisterArtifact(input)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.Snapshot("r")
	if len(got.Artifacts) != 1 || got.Artifacts[0].ID != id || got.Recording != rec {
		t.Fatal(got)
	}
	got.Artifacts[0].ID = "changed"
	again, _ := s.Snapshot("r")
	if again.Artifacts[0].ID != id {
		t.Fatal("snapshot changed stored artifact")
	}
}

func TestRunStoreConcurrentAccess(t *testing.T) {
	var s RunStore
	if err := s.Start("run", "session", ""); err != nil {
		t.Fatal(err)
	}
	const count = 64
	var wg sync.WaitGroup
	for n := 1; n <= count; n++ {
		wg.Add(1)
		go func(step int) {
			defer wg.Done()
			err := s.AppendStep(StepEvent{RunID: "run", SessionID: "session", StepNo: step,
				OccurredAt: time.Now(), Action: "click", Status: "succeeded"})
			if err != nil {
				t.Error(err)
			}
			view, ok := s.Snapshot("run")
			if !ok || len(view.Steps) == 0 {
				t.Error("missing steps")
			}
			for i := 1; i < len(view.Steps); i++ {
				if view.Steps[i-1].StepNo >= view.Steps[i].StepNo {
					t.Error("unordered snapshot")
				}
			}
		}(n)
	}
	wg.Wait()
	view, _ := s.Snapshot("run")
	if len(view.Steps) != count {
		t.Fatalf("got %d steps", len(view.Steps))
	}
}
