package runs

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"minibrowser/backend/internal/evaluation"
)

func TestHistoryUpgradeAndAssets(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// 从没有评测表的旧库启动，保留已有步骤。
	legacy, err := sql.Open("sqlite", path)
	must(err)
	_, err = legacy.Exec(`
 CREATE TABLE runs(run_id TEXT PRIMARY KEY,goal TEXT,start_url TEXT,status TEXT,session_id TEXT,
 session_status TEXT,preview_url TEXT,result TEXT,error TEXT,created_at TEXT,updated_at TEXT);
 CREATE TABLE run_steps(run_id TEXT, step INTEGER, occurred_at TEXT, action TEXT,status TEXT,summary TEXT,PRIMARY KEY(run_id,step));
 INSERT INTO runs VALUES('old','goal','https://example.org','running','sid','ready',NULL,NULL,NULL,'2026-12-01T02:00:00Z',NULL);
 INSERT INTO run_steps VALUES('old',1,'2026-12-01T02:00:03.125Z','open','succeeded','legacy');
 `)
	must(err)
	must(legacy.Close())
	db, err := OpenSQLite(path)
	must(err)
	repo := NewSQLiteRunRepository(db)
	items, err := repo.EvaluationHistory(ctx)
	must(err)
	if len(items) != 1 || items[0].RunID != "old" || items[0].DurationMS != nil || items[0].Passed != nil {
		t.Fatal(items)
	}
	v, err := repo.EvaluationSnapshot(ctx, "old")
	must(err)
	if len(v.Steps) != 1 || v.Steps[0].Observation != "legacy" || v.Actual != "" {
		t.Fatal(v)
	}
	if err := repo.BindSession(ctx, "old", Session{SessionID: "sid"}, 1); !errors.Is(err, ErrExecutionResultConflict) {
		t.Fatal(err)
	}
	if err := repo.BindSession(ctx, "unknown", Session{SessionID: "sid"}, 1); !errors.Is(err, ErrRunNotFound) {
		t.Fatal(err)
	}
	for _, ref := range []string{"C:/temp/private", "file:///private", "//other", "https://u:p@example.org", "/file?token=example", "javascript:alert(1)"} {
		if err := repo.RegisterStepArtifact(ctx, "old", "sid", 1, evaluation.ArtifactDownload, ref); err == nil {
			t.Fatalf("unsafe ref %s", ref)
		}
	}
	if err := repo.RegisterStepArtifact(ctx, "old", "sid", 2, evaluation.ArtifactDownload, "/files/a"); err == nil {
		t.Fatal("wrong step")
	}
	if err := repo.RegisterStepArtifact(ctx, "old", "other", 1, evaluation.ArtifactDownload, "/files/a"); err == nil {
		t.Fatal("wrong session")
	}
	for range 2 {
		must(repo.RegisterStepArtifact(ctx, "old", "sid", 1, evaluation.ArtifactDownload, "/files/a.csv"))
	}
	rec := evaluation.Recording{Ref: "/files/old.webm", StartedAt: time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)}
	if err := repo.RegisterRecording(ctx, "old", "other", rec); err == nil {
		t.Fatal("wrong session")
	}
	must(repo.RegisterRecording(ctx, "old", "sid", rec))
	if err := repo.RegisterRecording(ctx, "old", "sid", rec); err == nil {
		t.Fatal("duplicate recording")
	}
	must(db.Close())
	db, err = OpenSQLite(path)
	must(err)
	defer db.Close()
	v, err = NewSQLiteRunRepository(db).EvaluationSnapshot(ctx, "old")
	must(err)
	if len(v.Artifacts) != 1 || v.Artifacts[0].SourceRef != "/files/a.csv" || v.Artifacts[0].StepNo != 1 || v.Artifacts[0].SessionID != "sid" {
		t.Fatal(v)
	}
	pos, err := v.Recording.Locate("old", 1, v.Steps)
	must(err)
	if pos.OffsetMS != 3125 || pos.RecordingRef != rec.Ref {
		t.Fatal(pos)
	}
}

func TestConcurrentStepReservation(t *testing.T) {
	ctx := t.Context()
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "race.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := NewSQLiteRunRepository(db)
	if err := repo.Create(ctx, &Run{RunID: "r", CreatedAt: time.Now(), Status: RunStatusRunning}); err != nil {
		t.Fatal(err)
	}
	session := Session{SessionID: "s", Status: "ready"}
	results := make(chan error, 8)
	for range cap(results) {
		go func() { results <- repo.BindSession(ctx, "r", session, 2) }()
	}
	winners := 0
	for range cap(results) {
		err := <-results
		if err == nil {
			winners++
		} else if !errors.Is(err, ErrExecutionResultConflict) {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("expected one reservation, got %d", winners)
	}
	if err := repo.UpdateSession(ctx, "r", &Session{SessionID: "other"}); !errors.Is(err, ErrExecutionResultConflict) {
		t.Fatal("session changed", err)
	}
	if err := repo.BindSession(ctx, "r", session, 1); err != nil {
		t.Fatal(err)
	}
	step := evaluation.StepEvent{RunID: "r", SessionID: "other", StepNo: 2, Status: "succeeded", OccurredAt: time.Now(), Action: "click", Change: "changed", Observation: "Final"}
	if err := repo.CompleteStep(ctx, step); !errors.Is(err, ErrExecutionResultConflict) {
		t.Fatal("wrong session", err)
	}
	step.SessionID = "s"
	if err := repo.CompleteStep(ctx, step); err != nil {
		t.Fatal(err)
	}
	step.StepNo = 1
	step.Observation = "First"
	if err := repo.CompleteStep(ctx, step); err != nil {
		t.Fatal(err)
	}
	view, err := repo.EvaluationSnapshot(ctx, "r")
	if err != nil || len(view.Steps) != 2 || view.Steps[0].StepNo != 1 || view.Actual != "Final" {
		t.Fatal(view, err)
	}
}
