
package runs

import (
	"context"
	"path/filepath"
	"testing"
)
//这里我们测试的是service能不能正常创建调取相关的操作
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

	// 验证数据库中确实保存了 Run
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
}

//这里我们测试如果前端给的goal没有那么后面的操作会不会运行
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

    if err == nil {
        t.Fatal("expected error for empty goal")
    }

    if resp != nil {
        t.Fatal("expected nil response")
    }
}

//这里我们测试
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

	if err == nil {
		t.Fatal("expected error for invalid URL")
	}

	if resp != nil {
		t.Fatal("expected nil response")
	}
}