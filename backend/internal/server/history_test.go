package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
		t.Setenv("MBA_ARTIFACTS_DIR", t.TempDir())
		page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/report.csv" {
				w.Header().Set("Content-Type", "text/csv")
				w.Header().Set("Content-Disposition", "attachment; filename=report.csv")
				fmt.Fprint(w, "month,amount\n")
				w.(http.Flusher).Flush()
				if r.URL.Query().Get("case") == "0" {
					time.Sleep(500 * time.Millisecond) // 让下载跨过首次目录扫描窗口
				}
				fmt.Fprintf(w, "2026-11,12%s\n", r.URL.Query().Get("case"))
				return
			}
			fmt.Fprintf(w, `<title>Home</title><a href="/report.csv?case=%s" download
				onclick="document.title='Sales';this.innerText='Done'">Details</a>`, r.URL.Query().Get("case"))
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
			postHistory(t, h, "/api/v1/sessions", browser.CreateSessionReq{RunID: id, ProjectID: "test", ClientRequestID: id,
				TimeoutMinutes: 2, StartURL: url, Viewport: browser.Viewport{W: 480, H: 320}}, 202, &session)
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
			if live {
				a.URL = fmt.Sprintf("%s?case=%d", url, i)
			}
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
	if live {
		must(deps.Sessions.Stop(sid, "done"))
	}
	must(db.Close())
	db, err = runs.OpenSQLite(path)
	must(err)
	repo = runs.NewSQLiteRunRepository(db)
	h = NewRouter(Deps{Runs: runs.NewRunHandler(runs.NewRunService(repo)), History: repo})
	var overview evaluation.Overview
	getJSON(t, h, "/api/evaluations", 200, &overview)
	category := "点击超时"
	if live {
		category = "元素未找到"
	}
	if len(overview.Items) != 4 || overview.Finished != 4 || overview.Succeeded != 3 ||
		overview.Evaluated != 3 || overview.Passed != 1 || overview.Timed != 4 ||
		overview.Categories[category] != 1 || overview.Categories["标题不符"] != 1 {
		t.Fatalf("overview does not match browser results: %+v", overview)
	}
	for i, id := range ids {
		var d runs.GetRunResponse
		getJSON(t, h, "/runs/"+id, 200, &d)
		if d.RunID != id || d.Session == nil || d.Session.SessionID != sid || len(d.Steps) != 2 || d.Steps[0].Step != 1 || d.Steps[1].Step != 2 {
			t.Fatal(d)
		}
		prefix := "/api/runs/" + id
		var files struct{ Artifacts []evaluation.Artifact }
		getJSON(t, h, prefix+"/artifacts", 200, &files)
		if live {
			wantCSV := []string{"2026-11,120", "", "2026-11,122", "2026-11,123"}
			checkChromeArtifacts(t, h, files.Artifacts, id, sid, ids[(i+1)%len(ids)], wantCSV[i])
		} else if i == 0 {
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
			if v.Evidence == nil || v.Evidence.Action != "click" || v.Evidence.ErrorCode != code ||
				v.Evidence.ScreenshotID != "" || v.Evidence.RecordingOffsetMS != nil {
				t.Fatalf("补登记前的失败证据：%+v", v.Evidence)
			}
			// 运行结束后补登记，使用测试引用验证查询结果，不依赖文件服务。
			must(repo.RegisterStepArtifact(ctx, id, sid, 2, evaluation.ArtifactScreenshot, "/files/click.png"))
			must(repo.RegisterRecording(ctx, id, sid, evaluation.Recording{
				Ref: "/files/run.mp4", StartedAt: list.Steps[1].OccurredAt.Add(-1250 * time.Millisecond),
			}))
			var updated evaluation.Verdict
			getJSON(t, h, prefix+"/evaluation", 200, &updated)
			proof := updated.Evidence
			if updated.Passed || updated.Reason != v.Reason || proof == nil || proof.ScreenshotID == "" ||
				proof.Screenshot != "/files/click.png" || proof.RecordingRef != "/files/run.mp4" ||
				proof.RecordingOffsetMS == nil || *proof.RecordingOffsetMS != 1250 {
				t.Fatalf("补登记后的失败证据：%+v", proof)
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

// 会话已停止、数据库已重开。同一会话的不同任务复用步号和下载文件名。
func checkChromeArtifacts(t *testing.T, h http.Handler, files []evaluation.Artifact, id, sid, otherID, wantCSV string) {
	t.Helper()
	want := map[int][]evaluation.ArtifactKind{1: {evaluation.ArtifactScreenshot}}
	if wantCSV != "" {
		want[2] = []evaluation.ArtifactKind{evaluation.ArtifactScreenshot, evaluation.ArtifactDownload}
	}
	request := func(method, ref string, status int) *bytes.Buffer {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, ref, nil))
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d", method, ref, w.Code, status)
		}
		return w.Body
	}
	for _, file := range files {
		if file.ID == "" || file.RunID != id || file.SessionID != sid || !strings.HasPrefix(file.SourceRef, "/api/runs/"+id+"/artifacts/") {
			t.Fatalf("产物归属不匹配: %+v", file)
		}
		kinds := want[file.StepNo]
		idx := slices.Index(kinds, file.Kind)
		if idx < 0 {
			t.Fatalf("重复或意外产物: %+v", file)
		}
		want[file.StepNo] = slices.Delete(kinds, idx, idx+1)
		request(http.MethodHead, file.SourceRef, 200)
		body := request(http.MethodGet, file.SourceRef, 200)
		if file.Kind == evaluation.ArtifactScreenshot {
			if _, err := jpeg.Decode(body); err != nil {
				t.Fatalf("第 %d 步截图不可读: %v", file.StepNo, err)
			}
		} else if body.String() != "month,amount\n"+wantCSV+"\n" {
			t.Fatalf("下载内容错误: %q", body)
		}
		request(http.MethodGet, strings.Replace(file.SourceRef, "/runs/"+id+"/", "/runs/"+otherID+"/", 1), 404)
	}
	for step, missing := range want {
		if len(missing) > 0 {
			t.Fatalf("运行 %s 第 %d 步缺少产物: %v，实际 %+v", id, step, missing, files)
		}
	}
}

func TestObservationHistory(t *testing.T) {
	ctx := t.Context()
	db, err := runs.OpenSQLite(filepath.Join(t.TempDir(), "observations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := runs.NewSQLiteRunRepository(db)
	svc := runs.NewRunService(repo)
	deps := Deps{Runs: runs.NewRunHandler(svc), History: repo}
	h := NewRouter(deps)
	session := runs.Session{SessionID: "shared", Status: "ready"}
	for _, tc := range []struct {
		name, expected, title, unavailable string
		err                                error
	}{
		{name: "match", expected: "Sales", title: "Sales"},
		{name: "mismatch", expected: "Home", title: "Sales"},
		{name: "no expectation", title: "Sales", unavailable: "创建任务时未设置预期标题 expectedTitle"},
		{name: "no title", expected: "Home", title: "  ", unavailable: "没有可核对的页面标题"},
		{name: "failed observation", expected: "Home", err: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			var created runs.CreateRunResponse
			postHistory(t, h, "/runs", runs.CreateRunRequest{
				Goal: "read title", StartURL: "https://example.org", ExpectedTitle: tc.expected,
			}, 202, &created)
			id := created.RunID
			must(svc.HandleExecutionResult(ctx, agent.AgentExecuteResult{RunID: id, Status: agent.ExecuteStatusRunning}))
			// 后续成功观察必须取代旧标题，观察失败则保留上一次成功的证据。
			must(repo.BindSession(ctx, id, session, 1))
			must(repo.CompleteStep(ctx, evaluation.StepEvent{
				RunID: id, SessionID: session.SessionID, StepNo: 1, OccurredAt: time.Now(),
				Action: "open", Change: "navigated", Status: "succeeded", Observation: "Home",
			}))
			must(repo.BindSession(ctx, id, session, 2))
			req := browser.ObserveReq{RunID: id, StepNo: 2}
			snap := &browser.PageSnapshot{SessionID: session.SessionID, StepNo: 2, Title: tc.title}
			final := agent.AgentExecuteResult{RunID: id, Status: agent.ExecuteStatusCompleted, Result: "Home"}
			if tc.err != nil {
				snap = nil
				msg := "读取页面超时"
				final.Status, final.Error, final.Result = agent.ExecuteStatusFailed, &msg, ""
			}
			must(deps.recordObservation(ctx, session.SessionID, req, snap, tc.err))
			must(svc.HandleExecutionResult(ctx, final))
			path := "/api/runs/" + id + "/evaluation"
			if tc.unavailable != "" {
				var problem struct{ Code, Message string }
				getJSON(t, h, path, 409, &problem)
				if problem.Code != "EVALUATION_UNAVAILABLE" || problem.Message != tc.unavailable {
					t.Fatal(problem)
				}
				return
			}
			var v evaluation.Verdict
			getJSON(t, h, path, 200, &v)
			if tc.err != nil {
				if v.Passed || v.FailedStep != 2 || v.Actual != "Home" || v.Reason != "timeout 读取页面超时" {
					t.Fatal(v)
				}
			} else if v.Actual != tc.title || v.Passed != (tc.title == tc.expected) {
				t.Fatal(v)
			}
		})
	}
}

func TestObserveOnly(t *testing.T) {
	if os.Getenv("MBA_TEST_CHROME") != "1" {
		t.Skip("设置 MBA_TEST_CHROME=1 启动真实浏览器")
	}
	t.Setenv("MBA_ARTIFACTS_DIR", t.TempDir())
	ctx := t.Context()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<title>Home</title>")
	}))
	defer page.Close()

	db, err := runs.OpenSQLite(filepath.Join(t.TempDir(), "observe.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := runs.NewSQLiteRunRepository(db)
	svc := runs.NewRunService(repo)
	mgr := browser.NewManager(browser.SessionIdleTTL)
	mgr.Start(ctx)
	defer mgr.Close()
	h := NewRouter(Deps{Runs: runs.NewRunHandler(svc), History: repo, Sessions: mgr})

	var created runs.CreateRunResponse
	postHistory(t, h, "/runs", runs.CreateRunRequest{
		Goal: "read title", StartURL: page.URL, ExpectedTitle: "Home",
	}, 202, &created)
	id := created.RunID
	if err := svc.HandleExecutionResult(ctx, agent.AgentExecuteResult{
		RunID: id, Status: agent.ExecuteStatusRunning,
	}); err != nil {
		t.Fatal(err)
	}

	var session browser.CreateSessionResp
	postHistory(t, h, "/api/v1/sessions", browser.CreateSessionReq{
		RunID: id, ProjectID: "test", ClientRequestID: id, TimeoutMinutes: 2, StartURL: page.URL,
	}, 202, &session)
	url := "/api/v1/sessions/" + session.SessionID + "/observe"
	req := browser.ObserveReq{RunID: id, StepNo: 1}
	var snap browser.PageSnapshot
	postHistory(t, h, url, req, 200, &snap)
	var problem struct{ Code string }
	postHistory(t, h, url, req, 409, &problem)
	if problem.Code != "RUN_CONFLICT" {
		t.Fatal(problem)
	}
	if snap.Title != "Home" {
		t.Fatal(snap)
	}
	if err := svc.HandleExecutionResult(ctx, agent.AgentExecuteResult{
		RunID: id, Status: agent.ExecuteStatusCompleted, Result: "unrelated agent text",
	}); err != nil {
		t.Fatal(err)
	}
	var v evaluation.Verdict
	getJSON(t, h, "/api/runs/"+id+"/evaluation", 200, &v)
	if !v.Passed || v.Actual != "Home" || v.Expected != "Home" {
		t.Fatal(v)
	}
	var list struct{ Steps []evaluation.StepEvent }
	getJSON(t, h, "/api/runs/"+id+"/timeline", 200, &list)
	if len(list.Steps) != 1 || list.Steps[0].StepNo != 1 ||
		list.Steps[0].Action != "observe" || list.Steps[0].Observation != "Home" {
		t.Fatal(list)
	}
}
