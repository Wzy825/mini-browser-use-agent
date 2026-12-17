package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"minibrowser/backend/internal/agent"
	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"
)

func postHistory(t *testing.T, h http.Handler, path string, body any, status int, out any) {
	t.Helper()
	payload, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != status {
		t.Fatalf("%s: expected %d got %d %s", path, status, rec.Code, rec.Body)
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

// 默认使用可控动作回执。设置 MBA_TEST_CHROME=1 后另外验证完整浏览器 HTTP 路径。
func TestExecutionHistory(t *testing.T) {
	t.Run("receipts", func(t *testing.T) { testHistory(t, false) })
	if os.Getenv("MBA_TEST_CHROME") == "1" {
		t.Run("chrome", func(t *testing.T) { testHistory(t, true) })
	}
}

func testHistory(t *testing.T, live bool) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "history.db")
	db, err := runs.OpenSQLite(path)
	must(err)
	defer func() {
		if db != nil {
			db.Close()
		}
	}()
	repo := runs.NewSQLiteRunRepository(db)
	svc := runs.NewRunService(repo)
	deps := Deps{Runs: runs.NewRunHandler(svc), History: repo}
	url := "https://example.org/"
	if live {
		page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, "<title>Home</title><button onclick=\"document.title='Sales';this.innerText='Done'\">Details</button>")
		}))
		defer page.Close()
		url = page.URL
		deps.Sessions = browser.NewManager(browser.SessionIdleTTL)
		deps.Sessions.Start(ctx)
		defer deps.Sessions.Close()
	}
	h := NewRouter(deps)
	sid := "shared"
	var ids []string
	var problem struct{ Code string }
	for i, expected := range []string{"Sales", "Sales", "Different", ""} {
		var created runs.CreateRunResponse
		postHistory(t, h, "/runs", runs.CreateRunRequest{Goal: "read title", StartURL: url, ExpectedTitle: expected}, 202, &created)
		id := created.RunID
		ids = append(ids, id)
		if id == "" || created.Status != "pending" {
			t.Fatal(created)
		}
		prefix := "/api/runs/" + id
		var initial struct{ Steps []evaluation.StepEvent }
		getJSON(t, h, prefix+"/timeline", 200, &initial)
		if initial.Steps == nil || len(initial.Steps) != 0 {
			t.Fatal(initial)
		}
		must(svc.HandleExecutionResult(ctx, agent.AgentExecuteResult{RunID: id, Status: agent.ExecuteStatusRunning}))
		getJSON(t, h, prefix+"/evaluation", 409, &problem)
		if live && i == 0 {
			var session browser.CreateSessionResp
			postHistory(t, h, "/api/v1/sessions", browser.CreateSessionReq{RunID: id, ProjectID: "test", ClientRequestID: id, TimeoutMinutes: 2, StartURL: url}, 202, &session)
			sid = session.SessionID
			var pending runs.GetRunResponse
			getJSON(t, h, "/runs/"+id, 200, &pending)
			if sid == "" || pending.Session == nil || pending.Session.SessionID != sid {
				t.Fatal(pending)
			}
		}
		failed := i == 1
		target := "e1"
		msg := ""
		for n := 1; n <= 2; n++ {
			a := browser.Action{Type: "open", URL: url}
			if n == 2 {
				if failed {
					target = "e99999"
				}
				a = browser.Action{Type: "click", ElementID: target}
			}
			req := browser.ActReq{RunID: id, StepNo: n, Action: a}
			var resp browser.ActResp
			if live {
				p := "/api/v1/sessions/" + sid + "/act"
				postHistory(t, h, p, req, 200, &resp)
				postHistory(t, h, p, req, 409, &problem)
				if problem.Code != "RUN_CONFLICT" {
					t.Fatal(problem)
				}
				if n == 1 {
					if resp.Observed == nil || len(resp.Observed.Elements) != 1 || resp.Title != "Home" {
						t.Fatal(resp)
					}
					target = resp.Observed.Elements[0].ID
				}
			} else {
				session := runs.Session{SessionID: sid, Status: "ready"}
				must(repo.BindSession(ctx, id, session, n))
				if err := repo.BindSession(ctx, id, session, n); !errors.Is(err, runs.ErrExecutionResultConflict) {
					t.Fatal("duplicate step", err)
				}
				resp = browser.ActResp{RunID: id, SessionID: sid, StepNo: n, Status: "ok", Title: "Home", Change: "navigated"}
				if n == 2 {
					resp.Title = "Sales"
					resp.Change = "changed"
					if i == 0 {
						resp.Artifacts = []browser.ArtifactRef{{Ref: "/files/report.csv", Type: "download", StepNo: 2}}
					}
					if failed {
						resp.Title = ""
						resp.Change = ""
						resp.Status = "failed"
						resp.Error = browser.NewActionError(browser.ErrTimeout, "点击超时")
					}
				}
				must(deps.recordAction(ctx, sid, req, resp, time.Now()))
				if err := deps.recordAction(ctx, sid, req, resp, time.Now()); !errors.Is(err, runs.ErrExecutionResultConflict) {
					t.Fatal("duplicate receipt", err)
				}
			}
			if n == 2 && failed {
				if resp.Error == nil || !resp.Error.Retryable {
					t.Fatal(resp)
				}
				msg = resp.Error.Message
			} else if resp.Status != "ok" {
				t.Fatal(resp)
			}
		}
		if err := repo.BindSession(ctx, id, runs.Session{SessionID: "other"}, 3); !errors.Is(err, runs.ErrExecutionResultConflict) {
			t.Fatal("wrong session", err)
		}
		final := agent.AgentExecuteResult{RunID: id, Status: agent.ExecuteStatusCompleted, Result: "agent output"}
		if failed {
			final.Status = agent.ExecuteStatusFailed
			final.Error = &msg
			final.Result = ""
		}
		must(svc.HandleExecutionResult(ctx, final))
		must(svc.HandleExecutionResult(ctx, final))
		if err := repo.BindSession(ctx, id, runs.Session{SessionID: sid}, 3); !errors.Is(err, runs.ErrExecutionResultConflict) {
			t.Fatal("terminal", err)
		}
	}
	must(db.Close())
	db, err = runs.OpenSQLite(path)
	must(err)
	repo = runs.NewSQLiteRunRepository(db)
	h = NewRouter(Deps{Runs: runs.NewRunHandler(runs.NewRunService(repo)), History: repo})
	for i, id := range ids {
		var d runs.GetRunResponse
		getJSON(t, h, "/runs/"+id, 200, &d)
		if d.RunID != id || d.Session == nil || d.Session.SessionID != sid || len(d.Steps) != 2 || d.Steps[0].Step != 1 || d.Steps[1].Step != 2 {
			t.Fatal(d)
		}
		prefix := "/api/runs/" + id
		var files struct{ Artifacts []evaluation.Artifact }
		getJSON(t, h, prefix+"/artifacts", 200, &files)
		if !live && i == 0 {
			if len(files.Artifacts) != 1 || files.Artifacts[0].SourceRef != "/files/report.csv" || files.Artifacts[0].StepNo != 2 {
				t.Fatal(files)
			}
		} else if len(files.Artifacts) != 0 {
			t.Fatal(files)
		}
		var list struct{ Steps []evaluation.StepEvent }
		getJSON(t, h, prefix+"/timeline", 200, &list)
		if len(list.Steps) != 2 {
			t.Fatal(list)
		}
		for j, s := range list.Steps {
			if s.RunID != id || s.SessionID != sid || s.StepNo != j+1 || s.Action != []string{"open", "click"}[j] || s.OccurredAt.IsZero() || s.Status != d.Steps[j].Status {
				t.Fatal(s)
			}
		}
		if i == 3 {
			getJSON(t, h, prefix+"/evaluation", 409, &problem)
			continue
		}
		var v evaluation.Verdict
		getJSON(t, h, prefix+"/evaluation", 200, &v)
		t.Logf("run=%s session=%s status=%s passed=%v failed_step=%d reason=%s", id, sid, d.Status, v.Passed, v.FailedStep, v.Reason)
		if v.RunID != id || v.Passed != (i == 0) || v.Status != string(d.Status) {
			t.Fatal(v)
		}
		if i == 1 {
			code := browser.ErrTimeout
			if live {
				code = browser.ErrNotFound
			}
			e := list.Steps[1].Error
			if d.Status != "failed" || d.Error == nil || d.Error.Code != code || e == nil || e.Code != code || !e.Retryable || v.FailedStep != 2 || v.Reason != code+" "+e.Message || v.Actual != "Home" {
				t.Fatal(d, v, e)
			}
		} else if d.Status != "succeeded" || d.Error != nil || v.Actual != "Sales" || d.Result != "agent output" {
			t.Fatal(d, v)
		}
	}
	getJSON(t, h, "/api/runs/absent/timeline", 404, &problem)
	if problem.Code != "RUN_NOT_FOUND" {
		t.Fatal(problem)
	}
	must(db.Close())
	getJSON(t, h, "/api/runs/"+ids[0]+"/timeline", 500, &problem)
	if problem.Code != "RUN_HISTORY_ERROR" {
		t.Fatal(problem)
	}
}
