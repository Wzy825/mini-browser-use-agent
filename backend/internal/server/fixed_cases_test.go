package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minibrowser/backend/internal/agent"
	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"
)

// 复用 CLI 的正例和测试页。只替换模型选动作与 Worker 状态通知，浏览器和归档走正式接口。
func TestFixedEvaluationCases(t *testing.T) {
	const root = "testdata/evaluation"
	data, err := os.ReadFile(root + "/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []runs.CreateRunRequest
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != 2 || cases[0].ExpectedTitle != "报表首页" || cases[1].ExpectedTitle != "销售概览" {
		t.Fatalf("正式用例应只包含首页和详情两条正例: %+v", cases)
	}
	for _, c := range cases {
		if c.StartURL != "http://127.0.0.1:8765/" || strings.TrimSpace(c.Goal) == "" || strings.Contains(c.Goal, c.ExpectedTitle) {
			t.Fatalf("受控页面地址、目标或预期值隔离错误: %+v", c)
		}
	}
	if os.Getenv("MBA_TEST_CHROME") != "1" {
		t.Skip("用例清单检查通过，设置 MBA_TEST_CHROME=1 运行浏览器场景")
	}
	t.Setenv("MBA_ARTIFACTS_DIR", t.TempDir())
	page := httptest.NewServer(http.FileServer(http.Dir(root + "/site")))
	defer page.Close()
	db, err := runs.OpenSQLite(filepath.Join(t.TempDir(), "cases.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	repo := runs.NewSQLiteRunRepository(db)
	svc := runs.NewRunService(repo)
	mgr := browser.NewManager(browser.SessionIdleTTL)
	mgr.Start(t.Context())
	defer mgr.Close()
	h := NewRouter(Deps{Runs: runs.NewRunHandler(svc), History: repo, Sessions: mgr, CaptureFailures: true})
	var session browser.CreateSessionResp
	postHistory(t, h, "/api/v1/sessions", browser.CreateSessionReq{
		ProjectID: "test", ClientRequestID: "fixed", TimeoutMinutes: 2, StartURL: page.URL,
		Viewport: browser.Viewport{W: 640, H: 420},
	}, 202, &session)
	act := "/api/v1/sessions/" + session.SessionID + "/act"
	for _, tc := range []struct {
		name     string
		input    runs.CreateRunRequest
		action   browser.Action
		code     string
		wantPass bool
	}{
		{"读取首页标题", cases[0], browser.Action{}, "", true},
		{"点击查看详情", cases[1], browser.Action{Type: "click"}, "", true},
		{"页面加载失败", runs.CreateRunRequest{Goal: "打开缺失页面", ExpectedTitle: "详情"}, browser.Action{Type: "open", URL: page.URL + "/missing.html"}, browser.ErrNavigationFailed, false},
		{"点击不存在的元素", runs.CreateRunRequest{Goal: "点击不存在的元素", ExpectedTitle: "详情"}, browser.Action{Type: "click", ElementID: "e99999"}, browser.ErrNotFound, false},
		{"标题不匹配", runs.CreateRunRequest{Goal: "读取首页标题", ExpectedTitle: "错误标题"}, browser.Action{}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.input.StartURL = page.URL
			var created runs.CreateRunResponse
			postHistory(t, h, "/runs", tc.input, 202, &created)
			id := created.RunID
			if err := svc.HandleExecutionResult(t.Context(), agent.AgentExecuteResult{RunID: id, Status: agent.ExecuteStatusRunning}); err != nil {
				t.Fatal(err)
			}
			var home browser.ActResp
			postHistory(t, h, act, browser.ActReq{RunID: id, StepNo: 1, Action: browser.Action{Type: "open", URL: page.URL}}, 200, &home)
			if home.Status != browser.ActOK || home.Title != "报表首页" || home.Observed == nil {
				t.Fatalf("首页打开失败: %+v", home)
			}
			result := agent.AgentExecuteResult{RunID: id, Status: agent.ExecuteStatusCompleted, Result: home.Title}
			if tc.action.Type != "" {
				if tc.action.Type == "click" && tc.action.ElementID == "" {
					for _, el := range home.Observed.Elements {
						if el.Name == "查看详情" {
							tc.action.ElementID = el.ID
							break
						}
					}
					if tc.action.ElementID == "" {
						t.Fatal("未找到查看详情按钮")
					}
				}
				var action browser.ActResp
				postHistory(t, h, act, browser.ActReq{RunID: id, StepNo: 2, Action: tc.action}, 200, &action)
				result.Result = action.Title
				if action.Status == browser.ActFailed && action.Error != nil {
					result.Status, result.Error = agent.ExecuteStatusFailed, &action.Error.Message
				}
			}
			if err := svc.HandleExecutionResult(t.Context(), result); err != nil {
				t.Fatal(err)
			}
			var v evaluation.Verdict
			getJSON(t, h, "/api/runs/"+id+"/evaluation", 200, &v)
			if v.RunID != id || v.Expected != tc.input.ExpectedTitle || v.Passed != tc.wantPass || v.DurationMS == nil {
				t.Fatalf("评测结果错误: %+v", v)
			}
			if tc.code != "" {
				if v.Status != "failed" || v.FailedStep != 2 || v.Evidence == nil || v.Evidence.ErrorCode != tc.code ||
					v.Evidence.Screenshot != "/api/runs/"+id+"/artifacts/screenshots/2" {
					t.Fatalf("失败证据错误: %+v %+v", v, v.Evidence)
				}
			} else if v.Status != "succeeded" || v.FailedStep != 0 || v.Evidence != nil || (!tc.wantPass && (v.Actual != "报表首页" || v.Reason == "")) {
				t.Fatalf("执行状态与标题判定混淆: %+v", v)
			}
		})
	}
}
