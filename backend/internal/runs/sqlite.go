package runs

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

func OpenSQLite(dbPath string) (*sql.DB, error) {
	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}

	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)", filepath.ToSlash(dbPath))

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}

	db.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping sqlite database: %w", err)
	}

	if err := createTable(ctx, db); err != nil {
		db.Close()
		return nil, fmt.Errorf("initialize sqlite tables: %w", err)
	}
	return db, nil
}

func createTable(ctx context.Context, db *sql.DB) error {
	const schema = `
	CREATE TABLE IF NOT EXISTS runs (
		run_id TEXT PRIMARY KEY,
		goal TEXT NOT NULL,
		start_url TEXT NOT NULL,
		status TEXT NOT NULL,
		session_id TEXT,
		session_status TEXT,
		preview_url	TEXT,
		result TEXT,
		error  TEXT,
		created_at TEXT NOT NULL,
		updated_at TEXT NOT NULL,
		deleted_at TEXT
	);

	-- 终态会覆盖 updated_at，领取时在同一事务保留起点，不回填旧任务。
	CREATE TABLE IF NOT EXISTS run_execution_starts (
		run_id TEXT PRIMARY KEY REFERENCES runs(run_id) ON DELETE CASCADE,
		started_at TEXT NOT NULL
	);
	CREATE TRIGGER IF NOT EXISTS record_execution_start
	AFTER UPDATE OF status ON runs
	WHEN OLD.status='pending' AND NEW.status='running'
	BEGIN
		INSERT INTO run_execution_starts(run_id, started_at) VALUES(NEW.run_id, NEW.updated_at)
		ON CONFLICT(run_id) DO NOTHING;
	END;

	CREATE TABLE IF NOT EXISTS run_steps (
		run_id TEXT NOT NULL,
		step INTEGER NOT NULL,
		occurred_at  TEXT NOT NULL,
		action TEXT NOT NULL,
		status TEXT NOT NULL,
		summary TEXT,
		PRIMARY KEY (run_id, step),
		FOREIGN KEY(run_id) 
			REFERENCES runs(run_id)
			ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS run_expectations (
		run_id TEXT PRIMARY KEY REFERENCES runs(run_id) ON DELETE CASCADE,
		expected_title TEXT NOT NULL
	);

	-- 先占用步号再执行浏览器动作。仅完成的动作写入 run_steps。
	CREATE TABLE IF NOT EXISTS run_step_details (
		run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
		step INTEGER NOT NULL,
		element_id TEXT,
		page_change TEXT,
		step_error TEXT,
		PRIMARY KEY (run_id, step)
	);

	CREATE TABLE IF NOT EXISTS run_assets (
		id INTEGER PRIMARY KEY,
		run_id TEXT NOT NULL REFERENCES runs(run_id) ON DELETE CASCADE,
		step INTEGER,
		kind TEXT NOT NULL CHECK (kind IN ('screenshot','download','recording')),
		ref TEXT NOT NULL,
		started_at TEXT,
		FOREIGN KEY(run_id,step) REFERENCES run_steps(run_id,step) ON DELETE CASCADE,
		UNIQUE(run_id,step,kind,ref)
	);
	CREATE UNIQUE INDEX IF NOT EXISTS one_recording_per_run
	ON run_assets(run_id) WHERE kind='recording';

	CREATE TABLE IF NOT EXISTS pending_run_control (
		run_id TEXT PRIMARY KEY REFERENCES runs(run_id), message_id TEXT NOT NULL UNIQUE, action TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS run_control_events (
		message_id TEXT PRIMARY KEY, run_id TEXT NOT NULL, event TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS run_configs (
		run_id TEXT PRIMARY KEY REFERENCES runs(run_id), workflow_id TEXT NOT NULL,
		profile_id TEXT NOT NULL, confirm_sensitive INTEGER NOT NULL
	);
	CREATE INDEX IF NOT EXISTS run_workflow_history ON run_configs(workflow_id);
	CREATE TABLE IF NOT EXISTS run_waits (
		run_id TEXT PRIMARY KEY REFERENCES runs(run_id), kind TEXT NOT NULL,
		approval_id TEXT, action TEXT, description TEXT
	);
	CREATE TABLE IF NOT EXISTS run_approval_decisions (
		run_id TEXT NOT NULL, approval_id TEXT NOT NULL, decision TEXT NOT NULL,
		message_id TEXT NOT NULL UNIQUE, PRIMARY KEY(run_id, approval_id)
	);
	CREATE TABLE IF NOT EXISTS run_control_errors (
		run_id TEXT PRIMARY KEY, request_id TEXT NOT NULL, reason TEXT NOT NULL
	);
	CREATE TRIGGER IF NOT EXISTS finish_run_control AFTER UPDATE OF result, deleted_at ON runs
	WHEN NEW.result IS NOT NULL OR NEW.deleted_at IS NOT NULL
	BEGIN
		DELETE FROM run_waits WHERE run_id=NEW.run_id;
		DELETE FROM pending_run_control WHERE run_id=NEW.run_id;
	END;
	CREATE TABLE IF NOT EXISTS run_screenshots (
		asset_id INTEGER PRIMARY KEY REFERENCES run_assets(id) ON DELETE CASCADE,
		jpeg BLOB NOT NULL CHECK(length(jpeg) BETWEEN 1 AND 4194304)
	);

	CREATE TABLE IF NOT EXISTS outbox (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		message_id TEXT NOT NULL UNIQUE,
		run_id TEXT NOT NULL,
		routing_key TEXT NOT NULL,
		payload TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		attempts INTEGER NOT NULL DEFAULT 0,
		last_error TEXT,
		created_at TEXT NOT NULL,
		published_at TEXT,
		FOREIGN KEY(run_id)
			REFERENCES runs(run_id)
			ON DELETE CASCADE
	);

	CREATE INDEX IF NOT EXISTS idx_outbox_status_created
	ON outbox(status, created_at)
	`

	_, err := db.ExecContext(ctx, schema)
	if err != nil {
		return err
	}

	var exists int
	err = db.QueryRowContext(ctx,
		"SELECT 1 FROM pragma_table_info('runs') WHERE name = 'deleted_at'",
	).Scan(&exists)

	if err == nil {
		return nil
	}
	if err != sql.ErrNoRows {
		return fmt.Errorf("chech deleted_at column: %w", err)
	}

	_, err = db.ExecContext(ctx, "ALTER TABLE runs ADD COLUMN deleted_at TEXT")
	return err
}
