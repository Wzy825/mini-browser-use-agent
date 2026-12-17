package runs

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

// 测试 RunService 能否正常创建 Run 和 Outbox 消息。
func TestRunService_CreateRun(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	repo := NewSQLiteRunRepository(db)
	service := NewRunService(repo)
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

	// 验证 Outbox 消息是否成功写入。
	messages, err := repo.GetPendingMessages(ctx, 10)
	if err != nil {
		t.Fatalf("GetPendingMessages() failed: %v", err)
	}

	if len(messages) != 1 {
		t.Fatalf(
			"expected 1 pending outbox message, got %d",
			len(messages),
		)
	}

	message := messages[0]

	if message.MessageID == "" {
		t.Fatal("expected MessageID to be non-empty")
	}

	if message.RunID != resp.RunID {
		t.Fatalf(
			"expected outbox RunID %s, got %s",
			resp.RunID,
			message.RunID,
		)
	}

	if message.RoutingKey != "agent.execute" {
		t.Fatalf(
			"expected routing key agent.execute, got %s",
			message.RoutingKey,
		)
	}

	if message.Status != OutboxStatusPending {
		t.Fatalf(
			"expected outbox status pending, got %s",
			message.Status,
		)
	}

	if message.Attempts != 0 {
		t.Fatalf(
			"expected attempts 0, got %d",
			message.Attempts,
		)
	}

	if message.CreatedAt.IsZero() {
		t.Fatal("expected CreatedAt to be non-zero")
	}
}

// 测试 Goal 为空时，不创建 Run 和 Outbox 消息。
func TestRunService_CreateRunInvalidGoal(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	repo := NewSQLiteRunRepository(db)
	service := NewRunService(repo)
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
}

// 测试 StartURL 不合法时，不创建 Run 和 Outbox 消息。
func TestRunService_CreateRunInvalidURL(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	repo := NewSQLiteRunRepository(db)
	service := NewRunService(repo)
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
}

// 测试数据库创建失败时，Service 返回错误。
func TestRunService_CreateRunDatabaseFailed(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	repo := NewSQLiteRunRepository(db)

	// 关闭数据库，模拟数据库操作失败。
	if err := db.Close(); err != nil {
		t.Fatalf("db.Close() failed: %v", err)
	}

	service := NewRunService(repo)
	ctx := context.Background()

	req := CreateRunRequest{
		Goal:     "读取网页标题",
		StartURL: "https://example.com",
	}

	resp, err := service.CreateRun(ctx, req)

	if err == nil {
		t.Fatal("expected database error")
	}

	if resp != nil {
		t.Fatal("expected nil response")
	}
}
