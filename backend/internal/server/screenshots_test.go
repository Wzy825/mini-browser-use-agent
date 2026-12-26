package server

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"minibrowser/backend/internal/agent"
	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"

	"github.com/gin-gonic/gin"
)

func TestExclusiveStep(t *testing.T) {
	h := gin.New()
	h.Use(exclusiveStep())
	request := func(path string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		return w.Code
	}
	h.POST("/:id/observe", func(c *gin.Context) { c.Status(http.StatusNoContent) })
	h.POST("/:id/act", func(c *gin.Context) {
		if request("/one/observe") != 409 || request("/two/observe") != 204 {
			t.Error("step exclusion must be scoped to the active session")
		}
		c.Status(http.StatusNoContent)
	})
	if request("/one/act") != 204 || request("/one/observe") != 204 {
		t.Fatal("session still busy after step completed")
	}
}

func TestFailureScreenshot(t *testing.T) {
	ctx := t.Context()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(t.TempDir(), "screenshots.db")
	db, err := runs.OpenSQLite(path)
	must(err)
	defer db.Close()
	repo := runs.NewSQLiteRunRepository(db)
	for _, id := range []string{"first", "second"} {
		must(repo.Create(ctx, &runs.Run{RunID: id, CreatedAt: time.Now(), Status: runs.RunStatusRunning}))
		for n, status := range []string{"succeeded", "failed"} {
			must(repo.BindSession(ctx, id, runs.Session{SessionID: "shared"}, n+1))
			event := evaluation.StepEvent{RunID: id, SessionID: "shared", StepNo: n + 1,
				Action: "observe", OccurredAt: time.Now(), Status: status}
			if status == "failed" {
				event.Error = &evaluation.StepError{Code: "timeout", Message: "读取页面超时"}
			}
			must(repo.CompleteStep(ctx, event))
		}
	}
	var buf bytes.Buffer
	must(jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil))
	save := func(sid string, step int) error {
		return repo.SaveFailureScreenshot(ctx, "first", sid, step, buf.Bytes())
	}
	if !errors.Is(save("other", 2), runs.ErrExecutionResultConflict) ||
		!errors.Is(save("shared", 1), runs.ErrExecutionResultConflict) ||
		!errors.Is(save("shared", 3), runs.ErrExecutionResultConflict) {
		t.Fatal("accepted wrong session, successful step or unknown step")
	}
	if err := repo.SaveFailureScreenshot(ctx, "first", "shared", 2, []byte("invalid")); err == nil {
		t.Fatal("accepted invalid JPEG")
	}
	// 写入图片失败时，事务中先写入的产物索引也必须回滚。
	_, err = db.Exec("CREATE TEMP TRIGGER fail_write BEFORE INSERT ON run_screenshots BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	must(err)
	if err := save("shared", 2); err == nil {
		t.Fatal("expected screenshot write failure")
	}
	view, err := repo.EvaluationSnapshot(ctx, "first")
	must(err)
	if len(view.Artifacts) != 0 {
		t.Fatal("dangling artifact", view.Artifacts)
	}
	_, err = db.Exec("DROP TRIGGER fail_write")
	must(err)
	must(save("shared", 2))
	if !errors.Is(save("shared", 2), runs.ErrExecutionResultConflict) {
		t.Fatal("duplicate screenshot")
	}
	must(db.Close())
	reopened, err := runs.OpenSQLite(path)
	must(err)
	defer reopened.Close()
	h := NewRouter(Deps{History: runs.NewSQLiteRunRepository(reopened)})
	var files struct{ Artifacts []evaluation.Artifact }
	getJSON(t, h, "/api/runs/first/artifacts", 200, &files)
	if len(files.Artifacts) != 1 || files.Artifacts[0].SourceRef != "/api/runs/first/artifacts/screenshots/2" {
		t.Fatal(files)
	}
	for _, method := range []string{"GET", "HEAD"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, files.Artifacts[0].SourceRef, nil))
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/jpeg" ||
			w.Header().Get("Content-Length") != strconv.Itoa(buf.Len()) || w.Header().Get("Cache-Control") != "private, no-store" ||
			(method == "GET" && !bytes.Equal(w.Body.Bytes(), buf.Bytes())) || (method == "HEAD" && w.Body.Len() != 0) {
			t.Fatal(method, w.Code, w.Header(), w.Body.Len())
		}
	}
	var problem struct{ Code string }
	for _, url := range []string{"/api/runs/second/artifacts/screenshots/2", "/api/runs/first/artifacts/screenshots/1"} {
		getJSON(t, h, url, 404, &problem)
		if problem.Code != "SCREENSHOT_NOT_FOUND" {
			t.Fatal(problem)
		}
	}
	for _, step := range []string{"0", "-1", "2147483648", "abc"} {
		getJSON(t, h, "/api/runs/first/artifacts/screenshots/"+step, 400, &problem)
		if problem.Code != "INVALID_STEP_NO" {
			t.Fatal(problem)
		}
	}
}

func TestChromeFailureScreenshot(t *testing.T) {
	if os.Getenv("MBA_TEST_CHROME") != "1" {
		t.Skip("设置 MBA_TEST_CHROME=1 启动真实浏览器")
	}
	t.Setenv("MBA_ARTIFACTS_DIR", t.TempDir())
	ctx := t.Context()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "<title>Home</title><body style='background:lime'>Details</body>")
	}))
	defer page.Close()
	db, err := runs.OpenSQLite(filepath.Join(t.TempDir(), "chrome.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := runs.NewSQLiteRunRepository(db)
	svc := runs.NewRunService(repo)
	mgr := browser.NewManager(browser.SessionIdleTTL)
	mgr.Start(ctx)
	defer mgr.Close()
	h := NewRouter(Deps{Runs: runs.NewRunHandler(svc), History: repo, Sessions: mgr, CaptureFailures: true})
	var created runs.CreateRunResponse
	postHistory(t, h, "/runs", runs.CreateRunRequest{Goal: "click", StartURL: page.URL, ExpectedTitle: "Sales"}, 202, &created)
	id := created.RunID
	if err := svc.HandleExecutionResult(ctx, agent.AgentExecuteResult{RunID: id, Status: agent.ExecuteStatusRunning}); err != nil {
		t.Fatal(err)
	}
	var session browser.CreateSessionResp
	postHistory(t, h, "/api/v1/sessions", browser.CreateSessionReq{
		RunID: id, ProjectID: "test", ClientRequestID: id, TimeoutMinutes: 2, StartURL: page.URL,
	}, 202, &session)
	sid := session.SessionID
	prefix := "/api/v1/sessions/" + sid
	postHistory(t, h, prefix+"/observe", browser.ObserveReq{RunID: id, StepNo: 1}, 200, nil)
	var resp browser.ActResp
	postHistory(t, h, prefix+"/act", browser.ActReq{RunID: id, StepNo: 2,
		Action: browser.Action{Type: "click", ElementID: "e9999"}}, 200, &resp)
	if resp.Error == nil || resp.Error.Code != browser.ErrNotFound {
		t.Fatal(resp)
	}
	if err := mgr.Stop(sid, "done"); err != nil {
		t.Fatal(err)
	}
	if err := svc.HandleExecutionResult(ctx, agent.AgentExecuteResult{
		RunID: id, Status: agent.ExecuteStatusFailed, Error: &resp.Error.Message,
	}); err != nil {
		t.Fatal(err)
	}
	var v evaluation.Verdict
	var files struct{ Artifacts []evaluation.Artifact }
	getJSON(t, h, "/api/runs/"+id+"/evaluation", 200, &v)
	getJSON(t, h, "/api/runs/"+id+"/artifacts", 200, &files)
	if v.Passed || v.FailedStep != 2 || v.Evidence == nil || v.Evidence.ErrorCode != browser.ErrNotFound ||
		v.Evidence.Screenshot == "" || len(files.Artifacts) != 1 {
		t.Fatal(v, v.Evidence, files)
	}
	a := files.Artifacts[0]
	if a.ID != v.Evidence.ScreenshotID || a.SourceRef != v.Evidence.Screenshot || a.RunID != id ||
		a.SessionID != sid || a.StepNo != 2 || a.Kind != evaluation.ArtifactScreenshot {
		t.Fatal(a)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", a.SourceRef, nil))
	img, err := jpeg.Decode(w.Body)
	if err != nil {
		t.Fatal(w.Code, err)
	}
	r, g, b, _ := img.At(100, 100).RGBA()
	if r > 5000 || g < 60000 || b > 5000 {
		t.Fatal("截图与测试页面背景不符", r, g, b)
	}
}
