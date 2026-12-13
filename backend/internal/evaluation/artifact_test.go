package evaluation

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestArtifactStoreByRun(t *testing.T) {
	dir := t.TempDir()
	inputs := []ArtifactInput{
		{RunID: "run_ok", SessionID: "session_001", Kind: ArtifactDownload,
			Path: filepath.Join(dir, "report.csv"), StepNo: 2},
		{RunID: "run_failed", SessionID: "session_001", Kind: ArtifactScreenshot,
			Path: filepath.Join(dir, "failure.png"), StepNo: 2},
	}

	var store ArtifactStore
	ids := make([]string, 0, len(inputs))
	for _, input := range inputs {
		if err := os.WriteFile(input.Path, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
		id, err := store.Register(input)
		if err != nil {
			t.Fatalf("register %s: %v", input.RunID, err)
		}
		ids = append(ids, id)
	}
	if ids[0] == "" || ids[1] == "" || ids[0] == ids[1] {
		t.Fatalf("want distinct nonempty IDs, got %v", ids)
	}

	for i, input := range inputs {
		got := store.ByRun(input.RunID)
		want := Artifact{ID: ids[i], ArtifactInput: input}
		if len(got) != 1 || got[0] != want {
			t.Errorf("run %s: got %+v, want [%+v]", input.RunID, got, want)
		}
	}
	if got := store.ByRun("run_missing"); len(got) != 0 {
		t.Errorf("unknown run returned %+v", got)
	}
}

func TestArtifactStoreRejectsMissingFile(t *testing.T) {
	var store ArtifactStore
	input := ArtifactInput{
		RunID: "run_failed", SessionID: "session_001", Kind: ArtifactDownload,
		Path: filepath.Join(t.TempDir(), "missing.csv"),
	}

	if _, err := store.Register(input); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("want a file-not-found error, got %v", err)
	}
	if got := store.ByRun(input.RunID); len(got) != 0 {
		t.Fatalf("failed registration left an artifact: %+v", got)
	}
}
