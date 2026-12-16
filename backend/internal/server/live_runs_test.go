package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"
)

func TestSharedRouter(t *testing.T) {
	db, err := runs.OpenSQLite(filepath.Join(t.TempDir(), "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	store := &evaluation.RunStore{}
	router := NewRouter(Deps{
		Runs:        runs.NewRunHandler(runs.NewRunService(runs.NewSQLiteRunRepository(db))),
		Evaluations: store,
	})
	var health struct{ Status string }
	getJSON(t, router, "/health", 200, &health)
	if health.Status != "ok" {
		t.Fatal(health)
	}
	req := httptest.NewRequest(http.MethodPost, "/runs", strings.NewReader(`{"goal":"读取标题","startUrl":"https://example.org"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var created runs.CreateRunResponse
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &created) != nil || created.RunID == "" {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	var task runs.GetRunResponse
	getJSON(t, router, "/runs/"+created.RunID, 200, &task)
	if task.RunID != created.RunID || task.Status != runs.RunStatusPending {
		t.Fatal(task)
	}
	var recording browser.RecordingResp
	getJSON(t, router, "/api/v1/sessions/session_1/recording", 200, &recording)
	if recording.SessionID != "session_1" {
		t.Fatal(recording)
	}

	// 任务创建和评测登记是独立操作。只有执行模块写入后才有时间轴。
	path := "/api/runs/" + created.RunID + "/timeline"
	var problem struct{ Code string }
	getJSON(t, router, path, 404, &problem)
	if problem.Code != "RUN_NOT_FOUND" {
		t.Fatal(problem)
	}
	if err := store.Start(created.RunID, recording.SessionID, "销售概览"); err != nil {
		t.Fatal(err)
	}
	var view struct {
		RunID string `json:"run_id"`
	}
	getJSON(t, router, path, 200, &view)
	if view.RunID != created.RunID {
		t.Fatal(view)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("HEAD %s: %d", path, rec.Code)
	}
}

// 同一路由实例在执行前、执行中和结束后读取同一会话的两次运行。
func TestLiveRunQueries(t *testing.T) {
	var store evaluation.RunStore
	router := NewRouterWithRuns(&store)
	const (
		ok     = "/api/runs/ok/"
		failed = "/api/runs/failed/"
	)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var problem struct{ Code string }
	getJSON(t, router, failed+"timeline", 404, &problem)
	if problem.Code != "RUN_NOT_FOUND" {
		t.Fatal(problem)
	}
	start := time.Date(2026, 12, 16, 2, 0, 0, 0, time.UTC)
	for _, id := range []string{"ok", "failed"} {
		must(store.Start(id, "s", "销售概览"))
		must(store.AppendStep(evaluation.StepEvent{
			RunID: id, SessionID: "s", StepNo: 1, OccurredAt: start,
			Action: "open", Status: "succeeded", Change: "navigated",
		}))
	}
	var timeline struct{ Steps []evaluation.StepEvent }
	getJSON(t, router, failed+"timeline", 200, &timeline)
	if len(timeline.Steps) != 1 || timeline.Steps[0].RunID != "failed" {
		t.Fatal(timeline)
	}
	getJSON(t, router, failed+"evaluation", 409, &problem)
	if problem.Code != "EVALUATION_UNAVAILABLE" {
		t.Fatal(problem)
	}
	must(store.Finish("ok", "succeeded", "销售概览"))
	must(store.AppendStep(evaluation.StepEvent{
		RunID: "failed", SessionID: "s", StepNo: 2, OccurredAt: start.Add(12250 * time.Millisecond),
		Action: "click", Status: "failed", Change: "none",
		Error: &evaluation.StepError{Code: "ACTION_TIMEOUT", Message: "点击超时"},
	}))
	must(store.Finish("failed", "failed", ""))
	var pass, fail evaluation.Verdict
	getJSON(t, router, ok+"evaluation", 200, &pass)
	getJSON(t, router, failed+"evaluation", 200, &fail)
	if !pass.Passed || pass.RunID != "ok" || pass.Actual != "销售概览" || fail.Passed ||
		fail.RunID != "failed" || fail.FailedStep != 2 || fail.Reason != "ACTION_TIMEOUT 点击超时" {
		t.Fatalf("verdicts: %+v, %+v", pass, fail)
	}

	getJSON(t, router, failed+"replay?step_no=2", 404, &problem)
	if problem.Code != "REPLAY_NOT_FOUND" {
		t.Fatal(problem)
	}
	must(store.RegisterRecording("failed", "s", evaluation.Recording{Ref: "failed.mp4", StartedAt: start}))
	var position evaluation.ReplayPosition
	getJSON(t, router, failed+"replay?step_no=2", 200, &position)
	if position.RecordingRef != "failed.mp4" || position.OffsetMS != 12250 {
		t.Fatal(position)
	}
	getJSON(t, router, ok+"replay?step_no=1", 404, &problem)

	path := filepath.Join(t.TempDir(), "failure.png")
	must(os.WriteFile(path, []byte("fixture"), 0600))
	id, err := store.RegisterArtifact(evaluation.ArtifactInput{
		RunID: "failed", SessionID: "s", Kind: evaluation.ArtifactScreenshot, Path: path, StepNo: 2,
	})
	must(err)
	var evidence struct{ Artifacts []map[string]any }
	getJSON(t, router, failed+"artifacts", 200, &evidence)
	want := map[string]any{"artifact_id": id, "run_id": "failed", "session_id": "s",
		"kind": "screenshot", "step_no": float64(2)}
	if len(evidence.Artifacts) != 1 || !reflect.DeepEqual(evidence.Artifacts[0], want) {
		t.Fatal(evidence)
	}
	getJSON(t, router, ok+"artifacts", 200, &evidence)
	if evidence.Artifacts == nil || len(evidence.Artifacts) != 0 {
		t.Fatal(evidence)
	}
	getJSON(t, router, failed+"timeline", 200, &timeline)
	if len(timeline.Steps) != 2 || timeline.Steps[1].Error == nil || timeline.Steps[1].Error.Code != "ACTION_TIMEOUT" {
		t.Fatal(timeline)
	}
	getJSON(t, router, ok+"timeline", 200, &timeline)
	if len(timeline.Steps) != 1 || timeline.Steps[0].RunID != "ok" {
		t.Fatal(timeline)
	}
}
