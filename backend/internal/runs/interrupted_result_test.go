package runs

import (
	"context"
	"path/filepath"
	"testing"

	"minibrowser/backend/internal/agent"
)

func TestInterruptedResultCanFinishPendingRun(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := NewRunService(NewSQLiteRunRepository(db))
	ctx := context.Background()
	created, err := service.CreateRun(ctx, CreateRunRequest{Goal: "读取标题", StartURL: "https://example.org"})
	if err != nil {
		t.Fatal(err)
	}

	// Worker 可能在发布 running 之前退出；恢复时只发送最终失败结果。
	reason := "worker interrupted"
	result := agent.AgentExecuteResult{
		RunID:  created.RunID,
		Status: agent.ExecuteStatusFailed,
		Error:  &reason,
	}
	if err := service.HandleExecutionResult(ctx, result); err != nil {
		t.Fatalf("pending run rejected final failure: %v", err)
	}
	got, err := service.GetRun(ctx, created.RunID)
	if err != nil || got.Status != RunStatusFailed {
		t.Fatalf("interrupted run did not finish: %+v, %v", got, err)
	}

	// 延迟到达的 running 通知不能把终态改回 running。
	if err := service.HandleExecutionResult(ctx, agent.AgentExecuteResult{
		RunID: created.RunID, Status: agent.ExecuteStatusRunning,
	}); err != nil {
		t.Fatalf("late running notification rejected: %v", err)
	}
	again, err := service.GetRun(ctx, created.RunID)
	if err != nil || again.Status != RunStatusFailed {
		t.Fatalf("late running changed terminal status: %+v, %v", again, err)
	}
}
