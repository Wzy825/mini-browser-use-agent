package runs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"minibrowser/backend/internal/agent"
)

type recordedPublish struct {
	routingKey string
	payload    string
}

type recordingMessagePublisher struct {
	messages []recordedPublish
}

func (p *recordingMessagePublisher) PublishRaw(_ context.Context, routingKey string, payload []byte) error {
	p.messages = append(p.messages, recordedPublish{routingKey: routingKey, payload: string(payload)})
	return nil
}

func TestDeleteRunWritesCancelOutboxAndIgnoresLateResults(t *testing.T) {
	// 1. 在临时数据库创建一个尚未执行的任务。
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := NewSQLiteRunRepository(db)
	service := NewRunService(repo)
	ctx := context.Background()
	created, err := service.CreateRun(ctx, CreateRunRequest{Goal: "读取标题", StartURL: "https://example.org"})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteRun(ctx, created.RunID); err != nil {
		t.Fatal(err)
	}
	// 2. 删除后，任务列表与普通详情都不再展示它；重复删除返回未找到。
	listed, err := service.ListRuns(ctx)
	if err != nil || listed.Total != 0 {
		t.Fatalf("deleted run remains in list: %+v, %v", listed, err)
	}
	if _, err := service.GetRun(ctx, created.RunID); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("deleted run detail should be hidden: %v", err)
	}
	if err := service.DeleteRun(ctx, created.RunID); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("repeat delete should return not found: %v", err)
	}

	// 3. 执行消息和取消消息都保留在 Outbox 中。
	pending, err := repo.GetPendingMessages(ctx, 10)
	if err != nil || len(pending) != 2 {
		t.Fatalf("expected execute and cancel outbox messages: %v, %v", pending, err)
	}
	var cancel *OutboxMessage
	for i := range pending {
		if pending[i].RoutingKey == "agent.cancel" {
			cancel = &pending[i]
		}
	}
	if cancel == nil || cancel.RunID != created.RunID || cancel.MessageID == "" {
		t.Fatalf("cancel outbox message missing or invalid: %v", pending)
	}
	var payload struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal([]byte(cancel.Payload), &payload); err != nil || payload.RunID != created.RunID {
		t.Fatalf("invalid cancel payload: %q, %v", cancel.Payload, err)
	}
	publisher := &recordingMessagePublisher{}
	if err := NewOutboxPublisher(repo, publisher, 10, time.Second).publishBatch(ctx); err != nil {
		t.Fatalf("publish outbox: %v", err)
	}
	var publishedCancel bool
	for _, message := range publisher.messages {
		if message.routingKey == "agent.cancel" && message.payload == cancel.Payload {
			publishedCancel = true
		}
	}
	if !publishedCancel {
		t.Fatalf("cancel message was not published: %+v", publisher.messages)
	}

	// 4. 已删除的 Run 收到迟到的运行或完成消息时保持原状态。
	if err := service.HandleExecutionResult(ctx, agent.AgentExecuteResult{
		RunID: created.RunID, Status: agent.ExecuteStatusRunning,
	}); err != nil {
		t.Fatalf("late running result was not acknowledged: %v", err)
	}
	if err := service.HandleExecutionResult(ctx, agent.AgentExecuteResult{
		RunID: created.RunID, Status: agent.ExecuteStatusCompleted, Result: `"done"`,
	}); err != nil {
		t.Fatalf("late final result was not acknowledged: %v", err)
	}
	var status string
	if err := db.QueryRowContext(ctx, "SELECT status FROM runs WHERE run_id = ?", created.RunID).Scan(&status); err != nil || status != string(RunStatusPending) {
		t.Fatalf("deleted run changed status: %q, %v", status, err)
	}
}

func TestDeleteRunRollsBackWhenCancelOutboxInsertFails(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	repo := NewSQLiteRunRepository(db)
	service := NewRunService(repo)
	ctx := context.Background()
	created, err := service.CreateRun(ctx, CreateRunRequest{Goal: "读取标题", StartURL: "https://example.org"})
	if err != nil {
		t.Fatal(err)
	}
	pending, err := repo.GetPendingMessages(ctx, 10)
	if err != nil || len(pending) != 1 {
		t.Fatalf("expected execute outbox message: %v, %v", pending, err)
	}

	// 故意复用已有 message_id，让 Outbox 插入失败。
	err = repo.DeleteWithOutbox(ctx, created.RunID, &OutboxMessage{
		MessageID:  pending[0].MessageID,
		RunID:      created.RunID,
		RoutingKey: "agent.cancel",
		Payload:    `{"run_id":"` + created.RunID + `"}`,
		Status:     OutboxStatusPending,
		CreatedAt:  time.Now().UTC(),
	})
	if err == nil {
		t.Fatal("expected cancel outbox insert to fail")
	}
	if _, err := service.GetRun(ctx, created.RunID); err != nil {
		t.Fatalf("run was deleted without a cancel outbox message: %v", err)
	}
}

func TestOpenSQLiteMigratesDeletedAt(t *testing.T) {
	// 1. 人工创建一份没有 deleted_at 的旧版数据库。
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE runs (
		run_id TEXT PRIMARY KEY, goal TEXT NOT NULL, start_url TEXT NOT NULL,
		status TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	db, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	// 2. 连续启动两次，确认迁移只增加一次字段。
	db, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	rows, err := db.Query("PRAGMA table_info(runs)")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatal(err)
		}
		if name == "deleted_at" {
			count++
		}
	}
	if err := rows.Err(); err != nil || count != 1 {
		t.Fatalf("deleted_at migration failed: count=%d, err=%v", count, err)
	}
}
