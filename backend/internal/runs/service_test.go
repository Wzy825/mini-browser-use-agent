package runs

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"minibrowser/backend/internal/agent"
)

// FakeAgentPublisher 模拟 RabbitMQ 消息发布。
type FakeAgentPublisher struct {
	requests []agent.AgentExecuteRequest
	err      error
}

func (p *FakeAgentPublisher) PublishExecute(
	ctx context.Context,
	request agent.AgentExecuteRequest,
) error {
	if p.err != nil {
		return p.err
	}

	p.requests = append(p.requests, request)
	return nil
}

// 测试 RunService 能否正常创建 Run 并发布任务。
func TestRunService_CreateRun(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	repo := NewSQLiteRunRepository(db)
	publisher := &FakeAgentPublisher{}
	service := NewRunService(repo, publisher)
	ctx := context.Background()

	req := CreateRunRequest{
		Goal:     "读取网页标题",
		StartURL: "https://example.com",
	}

	resp, err := service.CreateRun(ctx, req)
	if err != nil {
		t.Fatalf("CreateRun() failed: %v", err)
	}

	if resp.RunID == "" {
		t.Fatal("expected RunID to be non-empty")
	}

	if resp.Status != RunStatusPending {
		t.Fatalf("expected status pending, got %s", resp.Status)
	}

	// 验证数据库中确实保存了 Run。
	got, err := repo.GetByID(ctx, resp.RunID)
	if err != nil {
		t.Fatalf("GetByID() failed: %v", err)
	}

	if got.Goal != req.Goal {
		t.Fatalf("expected goal %q, got %q", req.Goal, got.Goal)
	}

	if got.StartURL != req.StartURL {
		t.Fatalf("expected startUrl %q, got %q", req.StartURL, got.StartURL)
	}

	if got.Status != RunStatusPending {
		t.Fatalf("expected database status pending, got %s", got.Status)
	}

	// 验证任务是否成功发布。
	if len(publisher.requests) != 1 {
		t.Fatalf(
			"expected 1 published request, got %d",
			len(publisher.requests),
		)
	}

	published := publisher.requests[0]

	if published.MessageID == "" {
		t.Fatal("expected MessageID to be non-empty")
	}

	if published.RunID != resp.RunID {
		t.Fatalf(
			"expected published RunID %s, got %s",
			resp.RunID,
			published.RunID,
		)
	}

	if published.Goal != req.Goal {
		t.Fatalf(
			"expected published Goal %q, got %q",
			req.Goal,
			published.Goal,
		)
	}

	if published.Timestamp.IsZero() {
		t.Fatal("expected published Timestamp to be non-zero")
	}
}

// 测试 Goal 为空时，不执行后续操作。
func TestRunService_CreateRunInvalidGoal(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	repo := NewSQLiteRunRepository(db)
	publisher := &FakeAgentPublisher{}
	service := NewRunService(repo, publisher)
	ctx := context.Background()

	req := CreateRunRequest{
		Goal:     "   ",
		StartURL: "https://example.com",
	}

	resp, err := service.CreateRun(ctx, req)

	if !errors.Is(err, ErrInvalidGoal) {
		t.Fatalf("expected ErrInvalidGoal, got %v", err)
	}

	if resp != nil {
		t.Fatal("expected nil response")
	}

	if len(publisher.requests) != 0 {
		t.Fatal("expected no message to be published")
	}
}

// 测试 StartURL 不合法时，不执行后续操作。
func TestRunService_CreateRunInvalidURL(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	repo := NewSQLiteRunRepository(db)
	publisher := &FakeAgentPublisher{}
	service := NewRunService(repo, publisher)
	ctx := context.Background()

	req := CreateRunRequest{
		Goal:     "读取网页标题",
		StartURL: "ftp://example.com",
	}

	resp, err := service.CreateRun(ctx, req)

	if !errors.Is(err, ErrInvalidStartURL) {
		t.Fatalf("expected ErrInvalidStartURL, got %v", err)
	}

	if resp != nil {
		t.Fatal("expected nil response")
	}

	if len(publisher.requests) != 0 {
		t.Fatal("expected no message to be published")
	}
}

// 测试 RabbitMQ 发布失败时，Service 返回错误。
func TestRunService_CreateRunPublishFailed(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	repo := NewSQLiteRunRepository(db)

	publisher := &FakeAgentPublisher{
		err: errors.New("rabbitmq publish failed"),
	}

	service := NewRunService(repo, publisher)
	ctx := context.Background()

	req := CreateRunRequest{
		Goal:     "读取网页标题",
		StartURL: "https://example.com",
	}

	resp, err := service.CreateRun(ctx, req)

	if err == nil {
		t.Fatal("expected publish error")
	}

	if resp != nil {
		t.Fatal("expected nil response")
	}
}
