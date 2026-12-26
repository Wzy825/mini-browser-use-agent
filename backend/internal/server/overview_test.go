package server

import (
	"bytes"
	"database/sql"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"minibrowser/backend/internal/agent"
	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"
)

func seedOverview(t *testing.T, db *sql.DB) {
	t.Helper()
	ctx := t.Context()
	repo := runs.NewSQLiteRunRepository(db)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	base := time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC)
	for i, c := range []struct{ id, goal, status, expected, title, code string }{
		{"pass", "读取商品详情", "succeeded", "详情", "详情", ""},
		{"retry", "重试后读取报表", "succeeded", "报表", "报表", ""},
		{"wrong", "核对订单标题", "succeeded", "订单", "首页", ""},
		{"plain", "普通浏览任务", "succeeded", "", "首页", ""},
		{"missing", "检查页面标题", "succeeded", "首页", "", ""},
		{"blocked", "进入管理页面", "blocked", "后台", "", ""},
		{"pending", "导出清单", "pending", "", "", ""},
		{"running", "查询物流", "running", "物流", "", ""},
		{"element", "打开商品详情", "failed", "", "", "not_found"},
		{"timeout", "点击查看详情", "failed", "销售概览", "", "timeout"},
	} {
		created := base.Add(time.Duration(i) * time.Minute)
		must(repo.Create(ctx, &runs.Run{RunID: c.id, Goal: c.goal, CreatedAt: created, Status: runs.RunStatusPending}))
		if c.expected != "" {
			_, err := db.Exec("INSERT INTO run_expectations VALUES(?,?)", c.id, c.expected)
			must(err)
		}
		if c.status == "pending" {
			continue
		}
		// 排队 5 秒，不计入执行时长。重复领取不得重置起点。
		start := created.Add(5 * time.Second)
		_, err := db.Exec("UPDATE runs SET status='running',updated_at=? WHERE run_id=?", start.Format(time.RFC3339Nano), c.id)
		must(err)
		must(repo.UpdateStatus(ctx, c.id, runs.RunStatusRunning))
		if c.status == "running" {
			continue
		}
		step := func(no int, action, title, code string) {
			must(repo.BindSession(ctx, c.id, runs.Session{SessionID: "shared"}, no))
			ev := evaluation.StepEvent{RunID: c.id, SessionID: "shared", StepNo: no, OccurredAt: start, Action: action, Observation: title, Status: "succeeded"}
			if code != "" {
				ev.Status = "failed"
				ev.Error = &evaluation.StepError{Code: code, Message: "元素未找到"}
				if code == "timeout" {
					ev.Error.Message = "点击超时"
				}
			}
			must(repo.CompleteStep(ctx, ev))
		}
		if c.id == "retry" {
			step(1, "click", "", "timeout")
		}
		if c.title != "" {
			step(2, "observe", c.title, "")
			step(3, "finish", "不是页面标题", "")
		}
		if c.code != "" {
			step(1, "observe", "首页", "")
			step(2, "click", "", c.code)
			var buf bytes.Buffer
			must(jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil))
			must(repo.SaveFailureScreenshot(ctx, c.id, "shared", 2, buf.Bytes()))
		}
		var problem *string
		if c.status == "blocked" {
			msg := "需要人工登录"
			problem = &msg
		}
		must(repo.UpdateExecutionResult(ctx, c.id, runs.RunStatus(c.status), "done", problem))
		_, err = db.Exec("UPDATE runs SET updated_at=? WHERE run_id=?", start.Add(time.Duration(i+1)*time.Second).Format(time.RFC3339Nano), c.id)
		must(err)
	}
}

func TestOverview(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.db")
	db, err := runs.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	seedOverview(t, db)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = runs.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := NewRouter(Deps{History: runs.NewSQLiteRunRepository(db)})
	const url = "/api/evaluations"
	var o evaluation.Overview
	getJSON(t, h, url, 200, &o)
	if len(o.Items) != 10 || o.Items[0].RunID != "timeout" || o.Finished != 8 || o.Succeeded != 5 || o.Evaluated != 4 || o.Passed != 2 ||
		o.Timed != 8 || o.AverageMS == nil || *o.AverageMS != 5000 || !reflect.DeepEqual(o.Categories, map[string]int{"点击超时": 1, "元素未找到": 1, "标题不符": 1, "执行受阻": 1}) {
		t.Fatalf("wrong totals or categories: %+v", o)
	}
	for _, item := range o.Items {
		if item.Goal == "" || item.CreatedAt == nil {
			t.Fatal(item)
		}
		prefix := "/api/runs/" + item.RunID
		if item.Passed == nil {
			var unavailable struct {
				Code    string
				RunID   string `json:"run_id"`
				Failure *evaluation.FailureDetail
			}
			getJSON(t, h, prefix+"/evaluation", 409, &unavailable)
			if unavailable.Code != "EVALUATION_UNAVAILABLE" || unavailable.RunID != item.RunID {
				t.Fatal(item, unavailable)
			}
			if item.RunID == "element" {
				f := unavailable.Failure
				if f == nil || f.FailedStep != 2 || f.Evidence == nil || f.Evidence.Screenshot != prefix+"/artifacts/screenshots/2" || f.Evidence.ErrorCode != "not_found" {
					t.Fatal(f)
				}
			}
			if item.RunID == "blocked" && (unavailable.Failure == nil || unavailable.Failure.Reason != "需要人工登录") {
				t.Fatal(unavailable)
			}
			continue
		}
		var verdict evaluation.Verdict
		getJSON(t, h, prefix+"/evaluation", 200, &verdict)
		if verdict.DurationMS == nil || !reflect.DeepEqual(verdict.DurationMS, item.DurationMS) {
			t.Fatalf("运行 %s 的单次评测与概览耗时不一致: %+v, %+v", item.RunID, verdict, item)
		}
		if *item.Passed != verdict.Passed || item.Status != verdict.Status {
			t.Fatal(item, verdict)
		}
		if item.RunID == "timeout" && (verdict.FailedStep != 2 || verdict.Evidence == nil || verdict.Evidence.Screenshot != prefix+"/artifacts/screenshots/2") {
			t.Fatal(verdict)
		}
	}
	// 历史任务无起点、时间倒置均不参与平均，零时长仍是有效样本。
	if _, err := db.Exec(`DELETE FROM run_execution_starts WHERE run_id='plain';
 UPDATE runs SET updated_at=created_at WHERE run_id='missing';
 UPDATE runs SET updated_at=(SELECT started_at FROM run_execution_starts WHERE run_id='pass') WHERE run_id='pass'`); err != nil {
		t.Fatal(err)
	}
	var after evaluation.Overview
	getJSON(t, h, url, 200, &after)
	if after.Timed != 6 || after.AverageMS == nil || *after.AverageMS != 5000 || after.Items[9].DurationMS == nil || *after.Items[9].DurationMS != 0 {
		t.Fatal(after)
	}
	if _, err := db.Exec(`DELETE FROM run_execution_starts WHERE run_id='wrong';
 UPDATE runs SET updated_at=created_at WHERE run_id='timeout'`); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"pass", "wrong", "timeout"} {
		var v evaluation.Verdict
		getJSON(t, h, "/api/runs/"+id+"/evaluation", 200, &v)
		if id == "pass" && (v.DurationMS == nil || *v.DurationMS != 0) || id != "pass" && v.DurationMS != nil {
			t.Fatalf("运行 %s 的零值或缺失耗时处理错误: %+v", id, v)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	var problem struct{ Code string }
	getJSON(t, h, url, 500, &problem)
	if problem.Code != "RUN_HISTORY_ERROR" {
		t.Fatal(problem)
	}
}

func TestOverviewBlockedWaits(t *testing.T) {
	db, err := runs.OpenSQLite(filepath.Join(t.TempDir(), "waits.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()
	repo := runs.NewSQLiteRunRepository(db)
	svc := runs.NewRunService(repo)
	h := NewRouter(Deps{History: repo})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wait := func(event agent.AgentControlEvent) string {
		t.Helper()
		run, err := svc.CreateRun(ctx, runs.CreateRunRequest{Goal: "读取报表", ExpectedTitle: "报表", ConfirmSensitive: true})
		must(err)
		must(repo.UpdateStatus(ctx, run.RunID, runs.RunStatusRunning))
		event.RunID = run.RunID
		must(svc.HandleControlEvent(ctx, event))
		return run.RunID
	}
	overview := func() evaluation.Overview {
		t.Helper()
		var o evaluation.Overview
		getJSON(t, h, "/api/evaluations", 200, &o)
		return o
	}

	human := wait(agent.AgentControlEvent{MessageID: "human", Event: agent.ControlEventWaitHuman})
	approvalID, desc := "approve-1", "打开报表"
	approval := wait(agent.AgentControlEvent{MessageID: "approval", Event: agent.ControlEventApprovalRequired,
		ApprovalID: &approvalID, Action: "click", Description: &desc})
	o := overview()
	if len(o.Items) != 2 || o.Finished != 0 || o.Succeeded != 0 || o.Evaluated != 0 || o.Passed != 0 ||
		o.Timed != 0 || o.AverageMS != nil || len(o.Categories) != 0 {
		t.Errorf("active waits affected totals: %+v", o)
	}
	reasons := map[string]string{human: "human", approval: "approval"}
	for _, item := range o.Items {
		if item.Status != "blocked" || item.WaitReason == "" || item.WaitReason != reasons[item.RunID] ||
			item.Category != "" || item.Passed != nil || item.DurationMS != nil {
			t.Errorf("active wait marked as finished: %+v", item)
		}
		var detail struct {
			Code       string
			Status     string
			WaitReason string `json:"wait_reason"`
			Failure    *evaluation.FailureDetail
		}
		getJSON(t, h, "/api/runs/"+item.RunID+"/evaluation", 409, &detail)
		if detail.Code != "EVALUATION_UNAVAILABLE" || detail.Status != "blocked" ||
			detail.WaitReason != reasons[item.RunID] || detail.Failure != nil {
			t.Errorf("wrong waiting detail for %s: %+v", item.RunID, detail)
		}
	}

	// 写入最终结果时状态仍为 blocked，只有活跃等待记录被清除。
	reason := "无法登录"
	must(repo.UpdateExecutionResult(ctx, human, runs.RunStatusBlocked, "done", &reason))
	o = overview()
	if len(o.Items) != 2 || o.Finished != 1 || o.Timed != 1 || o.AverageMS == nil ||
		o.Evaluated != 0 || o.Categories["执行受阻"] != 1 {
		t.Fatalf("only the terminal block should count: %+v", o)
	}
	for _, item := range o.Items {
		if item.RunID == human && (item.WaitReason != "" || item.Category != "执行受阻" ||
			item.DurationMS == nil || *o.AverageMS != float64(*item.DurationMS)) {
			t.Fatalf("terminal block should be the only timing sample: %+v", item)
		}
	}

	// 审批通过并恢复后，同一运行只按最终结果统计一次。
	requestID, err := repo.EnqueueControl(ctx, agent.AgentControlRequest{MessageID: "approve", RunID: approval,
		Action: agent.ControlActionApprove, ApprovalID: &approvalID, Timestamp: time.Now().UTC()})
	must(err)
	must(svc.HandleControlEvent(ctx, agent.AgentControlEvent{MessageID: "resume", RunID: approval,
		Event: agent.ControlEventResumed, RequestID: &requestID, ApprovalID: &approvalID}))
	must(repo.BindSession(ctx, approval, runs.Session{SessionID: "session"}, 1))
	must(repo.CompleteStep(ctx, evaluation.StepEvent{RunID: approval, SessionID: "session", StepNo: 1,
		OccurredAt: time.Now().UTC(), Action: "observe", Observation: "报表", Status: "succeeded"}))
	must(repo.UpdateExecutionResult(ctx, approval, runs.RunStatusSucceeded, "done", nil))
	o = overview()
	if len(o.Items) != 2 || o.Finished != 2 || o.Succeeded != 1 || o.Timed != 2 || o.Evaluated != 1 ||
		o.Passed != 1 || !reflect.DeepEqual(o.Categories, map[string]int{"执行受阻": 1}) {
		t.Fatalf("wrong totals after resume: %+v", o)
	}

	// 删除也会清除 run_waits，不应凭空产生一条最终受阻记录。
	deleted := wait(agent.AgentControlEvent{MessageID: "delete", Event: agent.ControlEventWaitHuman})
	must(svc.DeleteRun(ctx, deleted))
	if after := overview(); !reflect.DeepEqual(after, o) {
		t.Fatalf("deleted wait affected overview: %+v", after)
	}
}

func TestOverviewEmptyAndDemo(t *testing.T) {
	var empty, demo evaluation.Overview
	getJSON(t, NewRouter(), "/api/evaluations", 200, &empty)
	if empty.Items == nil || len(empty.Items) != 0 || empty.AverageMS != nil || empty.Categories == nil {
		t.Fatal(empty)
	}
	h := NewDemoRouter()
	getJSON(t, h, "/api/evaluations", 200, &demo)
	if demo.Passed != 1 || demo.Evaluated != 2 || demo.Categories["点击超时"] != 1 || demo.Timed != 0 {
		t.Fatal(demo)
	}
	for method, status := range map[string]int{"HEAD": 200, "POST": 405} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, "/api/evaluations", nil))
		if w.Code != status {
			t.Fatal(w.Code)
		}
	}
	// 未知错误、同一运行的非末步错误和其他运行的失败不能错误归因。
	c := evaluation.TitleCase{RunID: "a", Status: "failed"}
	for _, step := range []evaluation.StepEvent{
		{RunID: "b", Status: "failed", Action: "click", Error: &evaluation.StepError{Code: "timeout"}},
		{RunID: "a", Status: "failed", Error: &evaluation.StepError{Code: "unknown"}},
		{RunID: "a", Status: "succeeded"},
	} {
		if got := c.HistoryItem(step); got.Category != "其他执行失败" || got.Passed != nil {
			t.Fatal(got)
		}
	}
}
