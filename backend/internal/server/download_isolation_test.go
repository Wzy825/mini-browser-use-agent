package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"minibrowser/backend/internal/agent"
	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"
)

func useChromeTestDirs(t *testing.T) {
	t.Helper()
	if os.Getenv("MBA_TEST_CHROME") != "1" {
		t.Skip("设置 MBA_TEST_CHROME=1 启动真实浏览器")
	}
	t.Setenv("MBA_ARTIFACTS_DIR", t.TempDir())
	profiles := t.TempDir()
	t.Setenv("MBA_TMP_DIR", profiles)
	t.Cleanup(func() {
		// Windows 上 Chrome 子进程可能在主进程退出后短暂占用字典文件。
		deadline := time.Now().Add(15 * time.Second)
		for {
			err := os.RemoveAll(profiles)
			if err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Errorf("清理浏览器临时目录失败: %v", err)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	})
}

// 同一页面连续执行两次下载。A 到 B 已发起下载才返回响应头，
// 两个下载开始事件都落在 B 的操作期间，B 只能读到自己的文件。
func TestChromeDelayedDownloadIsolation(t *testing.T) {
	useChromeTestDirs(t)
	aRequested, bRequested := make(chan struct{}), make(chan struct{})
	startA := sync.OnceFunc(func() { close(aRequested) })
	startB := sync.OnceFunc(func() { close(bRequested) })
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var owner string
		switch r.URL.Path {
		case "/":
			fmt.Fprint(w, `<title>Downloads</title><a href="/only-A.csv" download>A</a>
				<a href="/only-B.csv" download>B</a>`)
			return
		case "/only-A.csv":
			owner = "A"
			startA()
			select {
			case <-bRequested:
			case <-r.Context().Done():
				return
			}
		case "/only-B.csv":
			owner = "B"
			startB()
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/csv")
		w.Header().Set("Content-Disposition", "attachment; filename=only-"+owner+".csv")
		fmt.Fprintf(w, "owner\n%s\n", owner)
	}))
	defer page.Close()
	defer startB() // 测试在发起 B 前失败时释放 A。

	ctx := t.Context()
	db, err := runs.OpenSQLite(filepath.Join(t.TempDir(), "downloads.db"))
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
	var session browser.CreateSessionResp
	postHistory(t, h, "/api/v1/sessions", browser.CreateSessionReq{
		ProjectID: "test", ClientRequestID: "downloads", TimeoutMinutes: 2, StartURL: page.URL,
		Viewport: browser.Viewport{W: 480, H: 320},
	}, 202, &session)
	prefix := "/api/v1/sessions/" + session.SessionID
	download := func(owner string, requested <-chan struct{}) string {
		t.Helper()
		var run runs.CreateRunResponse
		postHistory(t, h, "/runs", runs.CreateRunRequest{Goal: "download " + owner, StartURL: page.URL}, 202, &run)
		if err := svc.HandleExecutionResult(ctx, agent.AgentExecuteResult{RunID: run.RunID, Status: agent.ExecuteStatusRunning}); err != nil {
			t.Fatal(err)
		}
		var snap browser.PageSnapshot
		if owner == "A" {
			var opened browser.ActResp
			postHistory(t, h, prefix+"/act", browser.ActReq{RunID: run.RunID, StepNo: 1,
				Action: browser.Action{Type: browser.ActionOpen, URL: page.URL}}, 200, &opened)
			if opened.Status != browser.ActOK || opened.Observed == nil {
				t.Fatalf("打开下载页失败: %+v", opened)
			}
			snap = *opened.Observed
		} else {
			// B 复用原页面，避免重新导航导致 Chrome 取消 A 的下载。
			postHistory(t, h, prefix+"/observe", browser.ObserveReq{RunID: run.RunID, StepNo: 1}, 200, &snap)
		}
		action := browser.Action{Type: browser.ActionClick}
		for _, el := range snap.Elements {
			if el.Name == owner {
				action.ElementID = el.ID
				break
			}
		}
		if action.ElementID == "" {
			t.Fatalf("未找到下载链接 %s: %+v", owner, snap)
		}
		var resp browser.ActResp
		postHistory(t, h, prefix+"/act", browser.ActReq{RunID: run.RunID, StepNo: 2, Action: action}, 200, &resp)
		if resp.Status != browser.ActOK {
			t.Fatalf("点击 %s 失败: %+v", owner, resp.Error)
		}
		select {
		case <-requested:
		case <-time.After(3 * time.Second):
			t.Fatalf("未收到 %s 的下载请求", owner)
		}
		if err := svc.HandleExecutionResult(ctx, agent.AgentExecuteResult{RunID: run.RunID, Status: agent.ExecuteStatusCompleted, Result: owner}); err != nil {
			t.Fatal(err)
		}
		return run.RunID
	}
	a := download("A", aRequested)
	b := download("B", bRequested)
	if err := mgr.Stop(session.SessionID, "done"); err != nil {
		t.Fatal(err)
	}

	check := func(id, otherID, owner string) int {
		t.Helper()
		var files struct{ Artifacts []evaluation.Artifact }
		getJSON(t, h, "/api/runs/"+id+"/artifacts", 200, &files)
		count := 0
		for _, f := range files.Artifacts {
			if f.Kind != evaluation.ArtifactDownload {
				continue
			}
			count++
			if f.RunID != id || f.SessionID != session.SessionID || f.StepNo != 2 ||
				!strings.HasPrefix(f.SourceRef, "/api/runs/"+id+"/artifacts/downloads/") {
				t.Fatalf("%s 产物归属错误: %+v", owner, f)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, f.SourceRef, nil))
			if w.Code != 200 || w.Body.String() != "owner\n"+owner+"\n" {
				t.Errorf("运行 %s 下载内容错误: %s HTTP %d %q", owner, f.SourceRef, w.Code, w.Body)
			}
			other := strings.Replace(f.SourceRef, "/runs/"+id+"/", "/runs/"+otherID+"/", 1)
			var problem struct{ Code string }
			getJSON(t, h, other, 404, &problem)
			if problem.Code != "ARTIFACT_NOT_FOUND" {
				t.Errorf("跨运行读取产物，返回错误码 %s", problem.Code)
			}
		}
		return count
	}
	// A 已在响应头返回前结束，允许不归档；B 必须保留自己的下载。
	if n := check(a, b, "A"); n > 1 {
		t.Errorf("运行 A 出现 %d 个下载", n)
	}
	if n := check(b, a, "B"); n != 1 {
		t.Errorf("运行 B 应只包含自己的下载，实际 %d 个", n)
	}
	entries, err := os.ReadDir(filepath.Join(browser.ArtifactsRoot(), session.SessionID))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasPrefix(entry.Name(), ".incoming") {
			t.Errorf("会话停止后仍有下载暂存目录 %s", entry.Name())
		}
	}
}
