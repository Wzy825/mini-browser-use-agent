package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"minibrowser/backend/internal/evaluation"
)

func getJSON(t *testing.T, router http.Handler, path string, status int, dst any) {
	t.Helper()
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
	if response.Code != status || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("GET %s: want JSON %d, got %d %s", path, status, response.Code, response.Body)
	}
	if err := json.Unmarshal(response.Body.Bytes(), dst); err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
}

func TestDemoTimeline(t *testing.T) {
	router := NewDemoRouter()
	for _, id := range []string{"run_ok", "run_failed"} {
		var result struct {
			RunID string                 `json:"run_id"`
			Steps []evaluation.StepEvent `json:"steps"`
		}
		getJSON(t, router, "/api/runs/"+id+"/timeline", 200, &result)
		if result.RunID != id || len(result.Steps) != 2 {
			t.Fatalf("unexpected timeline: %+v", result)
		}
		for i, step := range result.Steps {
			if step.RunID != id || step.StepNo != i+1 || step.SessionID != "session_001" || step.OccurredAt.IsZero() {
				t.Fatalf("run %s step %d: %+v", id, i+1, step)
			}
		}
		last := result.Steps[1]
		if id == "run_ok" {
			if last.Status != "succeeded" || last.Error != nil || last.Observation != "标题变为销售概览" {
				t.Errorf("unexpected successful step: %+v", last)
			}
		} else if last.Status != "failed" || last.Action != "click" || last.Error == nil ||
			last.Error.Code != "ACTION_TIMEOUT" || last.Error.Message != "点击超时" || !last.Error.Retryable {
			t.Errorf("unexpected failure: %+v", last)
		}
	}
}

func TestRunResponses(t *testing.T) {
	demo := NewDemoRouter()
	other := newRouter(runQueries{
		runs: []evaluation.TitleCase{
			{RunID: "wrong", Status: "succeeded", Expected: "销售概览", Actual: "报表首页"},
			{RunID: "empty", Status: "running"},
		},
		artifacts: []evaluation.Artifact{
			{ID: "a", ArtifactInput: evaluation.ArtifactInput{
				RunID: "wrong", SessionID: "s", Kind: evaluation.ArtifactScreenshot, Path: "private/secret.png"}},
		},
	})
	for _, tc := range []struct {
		router http.Handler
		path   string
		want   string
	}{
		{demo, "run_ok/artifacts", `{"run_id":"run_ok","artifacts":[{"artifact_id":"artifact_1","run_id":"run_ok","session_id":"session_001","kind":"download","step_no":2}]}`},
		{demo, "run_failed/artifacts", `{"run_id":"run_failed","artifacts":[{"artifact_id":"artifact_2","run_id":"run_failed","session_id":"session_001","kind":"screenshot","step_no":2}]}`},
		{demo, "run_ok/replay?step_no=1", `{"run_id":"run_ok","step_no":1,"recording_ref":"demo_ok.mp4","offset_ms":0}`},
		{demo, "run_failed/replay?step_no=2", `{"run_id":"run_failed","step_no":2,"recording_ref":"demo_failed.mp4","offset_ms":12250}`},
		{demo, "run_ok/evaluation", `{"run_id":"run_ok","status":"succeeded","expected":"销售概览","actual":"销售概览","passed":true}`},
		{demo, "run_failed/evaluation", `{"run_id":"run_failed","status":"failed","expected":"销售概览","actual":"","passed":false,"failed_step":2,"reason":"ACTION_TIMEOUT 点击超时",
			"evidence":{"action":"click","error_code":"ACTION_TIMEOUT","screenshot_id":"artifact_2","recording_ref":"demo_failed.mp4","recording_offset_ms":12250}}`},
		{other, "wrong/evaluation", `{"run_id":"wrong","status":"succeeded","expected":"销售概览","actual":"报表首页","passed":false,"reason":"预期 \"销售概览\"，实际 \"报表首页\""}`},
		{other, "wrong/artifacts", `{"run_id":"wrong","artifacts":[{"artifact_id":"a","run_id":"wrong","session_id":"s","kind":"screenshot"}]}`},
		{other, "empty/timeline", `{"run_id":"empty","steps":[]}`},
		{other, "empty/artifacts", `{"run_id":"empty","artifacts":[]}`},
	} {
		t.Run(tc.path, func(t *testing.T) {
			var got, want any
			getJSON(t, tc.router, "/api/runs/"+tc.path, 200, &got)
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %v, want %s", got, tc.want)
			}
		})
	}
}

func TestRunErrors(t *testing.T) {
	demo := NewDemoRouter()
	check := func(router http.Handler, path string, status int, code string) {
		t.Helper()
		var body struct{ Code, Message string }
		getJSON(t, router, "/api/runs/"+path, status, &body)
		if body.Code != code || body.Message == "" {
			t.Errorf("%s: want %s and message, got %+v", path, code, body)
		}
	}
	check(NewRouter(), "run_ok/timeline", 404, "RUN_NOT_FOUND")
	for _, path := range []string{"timeline", "artifacts", "replay?step_no=1", "evaluation"} {
		check(demo, "unknown/"+path, 404, "RUN_NOT_FOUND")
		response := httptest.NewRecorder()
		demo.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/runs/run_ok/"+path, nil))
		if response.Code != http.StatusMethodNotAllowed {
			t.Errorf("POST %s: got %d", path, response.Code)
		}
	}
	for _, query := range []string{"", "step_no=", "step_no=0", "step_no=-1", "step_no=2.5", "step_no=a",
		"step_no=2147483648", "step_no=1&step_no=2", "step_no=1&step_no=%ZZ"} {
		check(demo, "run_ok/replay?"+query, 400, "INVALID_STEP_NO")
	}
	check(demo, "run_ok/replay?step_no=3", 404, "REPLAY_NOT_FOUND")
	other := newRouter(runQueries{
		runs:       []evaluation.TitleCase{{RunID: "pending", Status: "running", Expected: "销售概览"}, {RunID: "bad_time"}},
		recordings: map[string]evaluation.Recording{"bad_time": {Ref: "demo.mp4"}},
	})
	check(other, "pending/replay?step_no=1", 404, "REPLAY_NOT_FOUND")
	check(other, "bad_time/replay?step_no=1", 500, "INVALID_REPLAY_DATA")
	check(other, "pending/evaluation", 409, "EVALUATION_UNAVAILABLE")
}
