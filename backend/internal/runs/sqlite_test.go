package runs

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestOpenSQLite(t *testing.T) {
	// 使用临时目录，避免污染项目中的真实数据库
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	// 初始化数据库
	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	// 检查两张表是否存在
	tables := []string{"runs", "run_steps"}

	for _, table := range tables {
		var name string

		err := db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`,
			table,
		).Scan(&name)

		if err != nil {
			t.Fatalf("table %s does not exist: %v", table, err)
		}

		if name != table {
			t.Errorf("expected table %s, got %s", table, name)
		}
	}

	// 检查外键约束是否启用
	var foreignKeysEnabled int

	err = db.QueryRow("PRAGMA foreign_keys").Scan(&foreignKeysEnabled)
	if err != nil {
		t.Fatalf("failed to query foreign_keys: %v", err)
	}

	if foreignKeysEnabled != 1 {
		t.Errorf("foreign keys should be enabled, got %d", foreignKeysEnabled)
	}
}


func TestRunStepsForeignKey(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	// 尝试插入一个不存在的 Run 对应的 Step
	_, err = db.Exec(`
		INSERT INTO run_steps (
			run_id, step, occurred_at, action, status
		) VALUES (?, ?, ?, ?, ?)
	`,
		"nonexistent_run",
		1,
		"2026-12-07T08:00:00Z",
		"open",
		"succeeded",
	)

	if err == nil {
		t.Fatal("expected foreign key constraint error, got nil")
	}
}


func TestRunStepsCascadeDelete(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	// 先创建一个 Run
	_, err = db.Exec(`
		INSERT INTO runs (
			run_id, goal, start_url, status, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?)
	`,
		"run_001",
		"读取网页标题",
		"https://example.test",
		"pending",
		"2026-12-07T08:00:00Z",
		"2026-12-07T08:00:00Z",
	)
	if err != nil {
		t.Fatalf("insert run failed: %v", err)
	}

	// 创建两个 Step
	for i := 1; i <= 2; i++ {
		_, err = db.Exec(`
			INSERT INTO run_steps (
				run_id, step, occurred_at, action, status
			) VALUES (?, ?, ?, ?, ?)
		`,
			"run_001",
			i,
			"2026-12-07T08:00:00Z",
			"open",
			"succeeded",
		)
		if err != nil {
			t.Fatalf("insert step %d failed: %v", i, err)
		}
	}

	// 删除父表中的 Run
	_, err = db.Exec(`DELETE FROM runs WHERE run_id = ?`, "run_001")
	if err != nil {
		t.Fatalf("delete run failed: %v", err)
	}

	// 检查子表中是否还存在 Step
	var count int

	err = db.QueryRow(
		`SELECT COUNT(*) FROM run_steps WHERE run_id = ?`,
		"run_001",
	).Scan(&count)

	if err != nil {
		t.Fatalf("count steps failed: %v", err)
	}

	if count != 0 {
		t.Errorf("expected 0 steps after cascade delete, got %d", count)
	}
}


func TestSQLiteRunRepository_CreateAndGetByID(t *testing.T) {
    // 1. 初始化临时数据库
    dbPath := filepath.Join(t.TempDir(), "agent.db")

    db, err := OpenSQLite(dbPath)
    if err != nil {
        t.Fatalf("OpenSQLite() failed: %v", err)
    }
    defer db.Close()

    // 2. 创建 Repository
    repo := NewSQLiteRunRepository(db)

    ctx := context.Background()

    // 3. 准备一个 Run
    createdAt := time.Date(
        2026, 12, 7,
        8, 30, 0, 0,
        time.UTC,
    )

    want := &Run{
        RunID:     "run_001",
        Goal:      "读取网页标题",
        StartURL:  "https://example.test",
        Status:    RunStatusPending,
        CreatedAt: createdAt,
    }

    // 4. 调用 Create 插入数据库
    err = repo.Create(ctx, want)
    if err != nil {
        t.Fatalf("Create() failed: %v", err)
    }

    // 5. 调用 GetByID 查询
    got, err := repo.GetByID(ctx, "run_001")
    if err != nil {
        t.Fatalf("GetByID() failed: %v", err)
    }

    // 6. 验证查询结果
    if got.RunID != want.RunID {
        t.Errorf("RunID: want %s, got %s", want.RunID, got.RunID)
    }

    if got.Goal != want.Goal {
        t.Errorf("Goal: want %s, got %s", want.Goal, got.Goal)
    }

    if got.StartURL != want.StartURL {
        t.Errorf("StartURL: want %s, got %s", want.StartURL, got.StartURL)
    }

    if got.Status != want.Status {
        t.Errorf("Status: want %s, got %s", want.Status, got.Status)
    }

    if !got.CreatedAt.Equal(want.CreatedAt) {
        t.Errorf("CreatedAt: want %v, got %v", want.CreatedAt, got.CreatedAt)
    }

    if got.Session != nil {
        t.Errorf("expected nil Session, got %+v", got.Session)
    }

    if len(got.Steps) != 0 {
        t.Errorf("expected 0 Steps, got %d", len(got.Steps))
    }
}


func TestSQLiteRunRepository_GetByIDNotFound(t *testing.T) {
    dbPath := filepath.Join(t.TempDir(), "agent.db")

    db, err := OpenSQLite(dbPath)
    if err != nil {
        t.Fatalf("OpenSQLite() failed: %v", err)
    }
    defer db.Close()

    repo := NewSQLiteRunRepository(db)

    ctx := context.Background()

    // 查询一个不存在的 Run
    got, err := repo.GetByID(ctx, "run_not_exist")

    if got != nil {
        t.Errorf("expected nil Run, got %+v", got)
    }

    if !errors.Is(err, ErrRunNotFound) {
        t.Fatalf("expected ErrRunNotFound, got %v", err)
    }
}


func TestSQLiteRunRepository_GetByIDWithSteps(t *testing.T) {
    dbPath := filepath.Join(t.TempDir(), "agent.db")

    db, err := OpenSQLite(dbPath)
    if err != nil {
        t.Fatalf("OpenSQLite() failed: %v", err)
    }
    defer db.Close()

    repo := NewSQLiteRunRepository(db)
    ctx := context.Background()

    // 先创建 Run
    run := &Run{
        RunID:     "run_001",
        Goal:      "读取网页标题",
        StartURL:  "https://example.test",
        Status:    RunStatusRunning,
        CreatedAt: time.Date(2026, 12, 7, 8, 30, 0, 0, time.UTC),
    }

    if err := repo.Create(ctx, run); err != nil {
        t.Fatalf("Create() failed: %v", err)
    }

    // 故意按照乱序插入 Step
    steps := []struct {
        step   int
        action string
    }{
        {step: 3, action: "extract_title"},
        {step: 1, action: "open_page"},
        {step: 2, action: "click_button"},
    }

    for _, item := range steps {
        _, err := db.ExecContext(ctx, `
            INSERT INTO run_steps (
                run_id,
                step,
                occurred_at,
                action,
                status
            ) VALUES (?, ?, ?, ?, ?)
        `,
            run.RunID,
            item.step,
            "2026-12-07T08:30:00Z",
            item.action,
            "succeeded",
        )

        if err != nil {
            t.Fatalf("insert step %d failed: %v", item.step, err)
        }
    }

    // 查询 Run
    got, err := repo.GetByID(ctx, run.RunID)
    if err != nil {
        t.Fatalf("GetByID() failed: %v", err)
    }

    // 验证 Step 数量
    if len(got.Steps) != 3 {
        t.Fatalf("expected 3 steps, got %d", len(got.Steps))
    }

    // 验证顺序和内容
    expected := []struct {
        step   int
        action string
    }{
        {step: 1, action: "open_page"},
        {step: 2, action: "click_button"},
        {step: 3, action: "extract_title"},
    }

    for i, want := range expected {
        if got.Steps[i].Step != want.step {
            t.Errorf(
                "Steps[%d].Step: want %d, got %d",
                i,
                want.step,
                got.Steps[i].Step,
            )
        }

        if got.Steps[i].Action != want.action {
            t.Errorf(
                "Steps[%d].Action: want %s, got %s",
                i,
                want.action,
                got.Steps[i].Action,
            )
        }
    }
}


func TestSQLiteRunRepository_GetByIDWithJSONFields(t *testing.T) {
    dbPath := filepath.Join(t.TempDir(), "agent.db")

    db, err := OpenSQLite(dbPath)
    if err != nil {
        t.Fatalf("OpenSQLite() failed: %v", err)
    }
    defer db.Close()

    repo := NewSQLiteRunRepository(db)
    ctx := context.Background()

    run := &Run{
        RunID:     "run_json",
        Goal:      "读取网页标题",
        StartURL:  "https://example.test",
        Status:    RunStatusSucceeded,
        CreatedAt: time.Date(2026, 12, 7, 8, 30, 0, 0, time.UTC),
    }

    if err := repo.Create(ctx, run); err != nil {
        t.Fatalf("Create() failed: %v", err)
    }

    // 模拟执行完成后写入 result 和 error
    _, err = db.ExecContext(ctx, `
        UPDATE runs
        SET result = ?, error = ?
        WHERE run_id = ?
    `,
        `{"title":"测试网页","url":"https://example.test"}`,
        `{"code":"TEST_ERROR","message":"测试错误"}`,
        run.RunID,
    )
    if err != nil {
        t.Fatalf("update JSON fields failed: %v", err)
    }

    got, err := repo.GetByID(ctx, run.RunID)
    if err != nil {
        t.Fatalf("GetByID() failed: %v", err)
    }

    // 验证 result
    result, ok := got.Result.(map[string]interface{})
    if !ok {
        t.Fatalf("expected result to be map, got %T", got.Result)
    }

    if result["title"] != "测试网页" {
        t.Errorf("expected title 测试网页, got %v", result["title"])
    }

    // 验证 error
    if got.Error == nil {
        t.Fatal("expected error to be non-nil")
    }

    if got.Error.Code != "TEST_ERROR" {
        t.Errorf("expected error code TEST_ERROR, got %s", got.Error.Code)
    }

    if got.Error.Message != "测试错误" {
        t.Errorf("expected error message 测试错误, got %s", got.Error.Message)
    }
}



func TestSQLiteRunRepository_UpdateSession(t *testing.T) {
    // 1. 初始化临时数据库
    dbPath := filepath.Join(t.TempDir(), "agent.db")

    db, err := OpenSQLite(dbPath)
    if err != nil {
        t.Fatalf("OpenSQLite() failed: %v", err)
    }
    defer db.Close()

    // 2. 创建 Repository
    repo := NewSQLiteRunRepository(db)
    ctx := context.Background()

    // 3. 先创建 Run
    run := &Run{
        RunID:     "run_001",
        Goal:      "读取网页标题",
        StartURL:  "https://example.com",
        Status:    RunStatusPending,
        CreatedAt: time.Now(),
    }

    if err := repo.Create(ctx, run); err != nil {
        t.Fatalf("Create() failed: %v", err)
    }

    // 4. 准备浏览器模块返回的 Session
    session := &Session{
        SessionID:  "session_001",
        Status:     "ready",
        PreviewURL: "http://localhost:3000/preview/session_001",
    }

    // 5. 更新数据库中的 Session
    if err := repo.UpdateSession(ctx, run.RunID, session); err != nil {
        t.Fatalf("UpdateSession() failed: %v", err)
    }

    // 6. 重新查询 Run
    got, err := repo.GetByID(ctx, run.RunID)
    if err != nil {
        t.Fatalf("GetByID() failed: %v", err)
    }

    // 7. 验证 Session
    if got.Session == nil {
        t.Fatal("expected session, got nil")
    }

    if got.Session.SessionID != session.SessionID {
        t.Errorf("SessionID: want %s, got %s",
            session.SessionID, got.Session.SessionID)
    }

    if got.Session.Status != session.Status {
        t.Errorf("Status: want %s, got %s",
            session.Status, got.Session.Status)
    }

    if got.Session.PreviewURL != session.PreviewURL {
        t.Errorf("PreviewURL: want %s, got %s",
            session.PreviewURL, got.Session.PreviewURL)
    }
}

func TestSQLiteRunRepository_UpdateSessionNotFound(t *testing.T) {
    dbPath := filepath.Join(t.TempDir(), "agent.db")

    db, err := OpenSQLite(dbPath)
    if err != nil {
        t.Fatalf("OpenSQLite() failed: %v", err)
    }
    defer db.Close()

    repo := NewSQLiteRunRepository(db)
    ctx := context.Background()

    session := &Session{
        SessionID:  "session_001",
        Status:     "ready",
        PreviewURL: "http://localhost:3000/preview/session_001",
    }

    err = repo.UpdateSession(ctx, "run_not_exist", session)

    if !errors.Is(err, ErrRunNotFound) {
        t.Fatalf("expected ErrRunNotFound, got %v", err)
    }
}


func TestSQLiteRunRepository_UpdateStatus(t *testing.T) {
	// 1. 初始化临时数据库
	dbPath := filepath.Join(t.TempDir(), "agent.db")

	db, err := OpenSQLite(dbPath)
	if err != nil {
		t.Fatalf("OpenSQLite() failed: %v", err)
	}
	defer db.Close()

	// 2. 创建 Repository
	repo := NewSQLiteRunRepository(db)
	ctx := context.Background()

	// 3. 创建一个初始状态为 pending 的 Run
	run := &Run{
		RunID:     "run_001",
		Goal:      "读取网页标题",
		StartURL:  "https://example.com",
		Status:    RunStatusPending,
		CreatedAt: time.Now().UTC(),
	}

	if err := repo.Create(ctx, run); err != nil {
		t.Fatalf("Create() failed: %v", err)
	}

	// 4. 更新 Run 状态为 running
	if err := repo.UpdateStatus(
		ctx,
		run.RunID,
		RunStatusRunning,
	); err != nil {
		t.Fatalf("UpdateStatus() failed: %v", err)
	}

	// 5. 重新查询 Run
	got, err := repo.GetByID(ctx, run.RunID)
	if err != nil {
		t.Fatalf("GetByID() failed: %v", err)
	}

	// 6. 验证状态
	if got.Status != RunStatusRunning {
		t.Errorf(
			"Status: want %s, got %s",
			RunStatusRunning,
			got.Status,
		)
	}
}


func TestSQLiteRunRepository_UpdateExecutionResult(t *testing.T) {
	// 每个子测试使用独立数据库
	newRepo := func(t *testing.T, createRun bool) *SQLiteRunRepository {
		t.Helper()

		dbPath := filepath.Join(t.TempDir(), "agent.db")

		db, err := OpenSQLite(dbPath)
		if err != nil {
			t.Fatalf("OpenSQLite() failed: %v", err)
		}

		t.Cleanup(func() {
			db.Close()
		})

		repo := NewSQLiteRunRepository(db)

		if createRun {
			run := &Run{
				RunID:     "run_001",
				Goal:      "读取网页标题",
				StartURL:  "https://example.com",
				Status:    RunStatusRunning,
				CreatedAt: time.Now().UTC(),
			}

			if err := repo.Create(context.Background(), run); err != nil {
				t.Fatalf("Create() failed: %v", err)
			}
		}

		return repo
	}

	ctx := context.Background()

	// 场景 1：正常写入终态结果
	t.Run("UpdateRunningRun", func(t *testing.T) {
		repo := newRepo(t, true)

		result := `{"title":"测试网页"}`

		err := repo.UpdateExecutionResult(
			ctx,
			"run_001",
			RunStatusSucceeded,
			result,
			nil,
		)

		if err != nil {
			t.Fatalf("UpdateExecutionResult() failed: %v", err)
		}

		got, err := repo.GetByID(ctx, "run_001")
		if err != nil {
			t.Fatalf("GetByID() failed: %v", err)
		}

		if got.Status != RunStatusSucceeded {
			t.Errorf("Status: want %s, got %s",
				RunStatusSucceeded, got.Status)
		}
	})

	// 场景 2：重复写入相同终态结果，应该幂等成功
	t.Run("DuplicateSameResult", func(t *testing.T) {
		repo := newRepo(t, true)

		result := `{"title":"测试网页"}`

		// 第一次写入
		err := repo.UpdateExecutionResult(
			ctx,
			"run_001",
			RunStatusSucceeded,
			result,
			nil,
		)
		if err != nil {
			t.Fatalf("first UpdateExecutionResult() failed: %v", err)
		}

		// 第二次写入相同结果
		err = repo.UpdateExecutionResult(
			ctx,
			"run_001",
			RunStatusSucceeded,
			result,
			nil,
		)

		if err != nil {
			t.Fatalf("duplicate result should be idempotent, got: %v", err)
		}
	})

	// 场景 3：重复写入不同结果，应该返回冲突
	t.Run("DuplicateDifferentResult", func(t *testing.T) {
		repo := newRepo(t, true)

		err := repo.UpdateExecutionResult(
			ctx,
			"run_001",
			RunStatusSucceeded,
			`{"title":"第一次结果"}`,
			nil,
		)
		if err != nil {
			t.Fatalf("first UpdateExecutionResult() failed: %v", err)
		}

		err = repo.UpdateExecutionResult(
			ctx,
			"run_001",
			RunStatusSucceeded,
			`{"title":"第二次结果"}`,
			nil,
		)

		if !errors.Is(err, ErrExecutionResultConflict) {
			t.Fatalf("expected ErrExecutionResultConflict, got: %v", err)
		}
	})

	// 场景 4：Run 不存在，应该返回 ErrRunNotFound
	t.Run("RunNotFound", func(t *testing.T) {
		repo := newRepo(t, false)

		err := repo.UpdateExecutionResult(
			ctx,
			"run_not_exist",
			RunStatusSucceeded,
			`{"title":"测试网页"}`,
			nil,
		)

		if !errors.Is(err, ErrRunNotFound) {
			t.Fatalf("expected ErrRunNotFound, got: %v", err)
		}
	})
}

