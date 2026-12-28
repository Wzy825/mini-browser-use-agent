package runs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"modernc.org/sqlite"
)

type SQLiteRunRepository struct {
	db *sql.DB
}

const (
	sqliteCodeBusy   = 5
	sqliteCodeLocked = 6
)

func NewSQLiteRunRepository(db *sql.DB) *SQLiteRunRepository {
	return &SQLiteRunRepository{
		db: db,
	}
}

func (r *SQLiteRunRepository) Create(ctx context.Context, run *Run) error {
	const query = `
        INSERT INTO runs (
            run_id,
            goal,
            start_url,
            status,
            created_at,
            updated_at
        ) VALUES (?, ?, ?, ?, ?, ?)
    `

	createdAt := run.CreatedAt.UTC().Format(time.RFC3339Nano)

	_, err := r.db.ExecContext(
		ctx,
		query,
		run.RunID,
		run.Goal,
		run.StartURL,
		run.Status,
		createdAt,
		createdAt,
	)

	if err != nil {
		return fmt.Errorf("create run: %w", err)
	}

	return nil
}

func (r *SQLiteRunRepository) CreateWithOutbox(
	ctx context.Context,
	run *Run,
	message *OutboxMessage,
) error {
	if run.RunID != message.RunID {
		return fmt.Errorf(
			"run ID mismatch: run=%s, message=%s",
			run.RunID,
			message.RunID,
		)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}

	defer tx.Rollback()

	createdAt := run.CreatedAt.UTC().Format(time.RFC3339Nano)

	const runQuery = `
		INSERT INTO runs (
			run_id,
			goal,
			start_url,
			status,
			created_at,
			updated_at
		)VALUES(?,?,?,?,?,?)
	`

	_, err = tx.ExecContext(
		ctx,
		runQuery,
		run.RunID,
		run.Goal,
		run.StartURL,
		run.Status,
		createdAt,
		createdAt,
	)
	if err != nil {
		return fmt.Errorf("insert run %w", err)
	}

	if run.ExpectedTitle != "" {
		if _, err := tx.ExecContext(ctx, "INSERT INTO run_expectations(run_id,expected_title) VALUES (?,?)",
			run.RunID, run.ExpectedTitle); err != nil {
			return fmt.Errorf("insert expectation: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, "INSERT INTO run_configs VALUES(?,?,?,?)", run.RunID, run.WorkflowID, run.ProfileID, run.ConfirmSensitive); err != nil {
		return err
	}

	const outboxQuery = `
		INSERT INTO outbox (
			message_id,
			run_id,
			routing_key,
			payload,
			status,
			attempts,
			last_error,
			created_at,
			published_at
		) VALUES(?,?,?,?,?,?,?,?,?)
	`
	messageCreatedAt := message.CreatedAt.UTC().Format(time.RFC3339Nano)

	var publishedAt any
	if message.PublishedAt != nil {
		publishedAt = message.PublishedAt.UTC().Format(time.RFC3339Nano)
	}

	_, err = tx.ExecContext(
		ctx,
		outboxQuery,
		message.MessageID,
		message.RunID,
		message.RoutingKey,
		message.Payload,
		message.Status,
		message.Attempts,
		message.LastError,
		messageCreatedAt,
		publishedAt,
	)
	if err != nil {
		return fmt.Errorf("insert outbox message: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}

func (r *SQLiteRunRepository) GetByID(
	ctx context.Context,
	runID string,
) (*Run, error) {
	const query = `
		SELECT
			run_id,
			goal,
			start_url,
			status,
			session_id,
			session_status,
			preview_url,
			result,
			error,
			created_at,
			(SELECT started_at FROM run_execution_starts WHERE run_id = runs.run_id),
			updated_at,
			COALESCE((SELECT expected_title FROM run_expectations WHERE run_id = runs.run_id), '')
		FROM runs
		WHERE run_id = ? AND deleted_at IS NULL
	`

	var run Run

	var sessionID sql.NullString
	var sessionStatus sql.NullString
	var previewURL sql.NullString
	var createdAt string
	var resultJSON sql.NullString
	var errorJSON sql.NullString

	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, query, runID).Scan(
		&run.RunID,
		&run.Goal,
		&run.StartURL,
		&run.Status,
		&sessionID,
		&sessionStatus,
		&previewURL,
		&resultJSON,
		&errorJSON,
		&createdAt,
		&run.startedAt,
		&run.updatedAt,
		&run.ExpectedTitle,
	)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRunNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("get run: %w", err)
	}

	if err := readControlDetail(ctx, tx, &run); err != nil {
		return nil, err
	}
	// 处理 Session
	if sessionID.Valid {
		run.Session = &Session{
			SessionID: sessionID.String,
		}

		if sessionStatus.Valid {
			run.Session.Status = sessionStatus.String
		}

		if previewURL.Valid {
			run.Session.PreviewURL = previewURL.String
		}
	}

	// 处理 Result
	if resultJSON.Valid {
		if err := json.Unmarshal(
			[]byte(resultJSON.String),
			&run.Result,
		); err != nil {
			return nil, fmt.Errorf("decode run result: %w", err)
		}
	}

	// 处理 Error
	if errorJSON.Valid {
		var runError RunError

		if err := json.Unmarshal(
			[]byte(errorJSON.String),
			&runError,
		); err != nil {
			return nil, fmt.Errorf("decode run error: %w", err)
		}

		run.Error = &runError
	}

	// 将数据库中的时间字符串还原为 time.Time
	run.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse run created_at: %w", err)
	}

	// 初始化为空切片，保证没有步骤时返回 []
	run.Steps = make([]Step, 0)

	const stepsQuery = `
        SELECT
            step,
            occurred_at,
            action,
            status,
            summary, COALESCE(element_id,''), COALESCE(page_change,''), step_error
        FROM run_steps LEFT JOIN run_step_details USING(run_id, step)
        WHERE run_id = ?
        ORDER BY step ASC
    `

	rows, err := tx.QueryContext(ctx, stepsQuery, runID)
	if err != nil {
		return nil, fmt.Errorf("get run steps: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var step Step
		var occurredAt string
		var summary, stepError sql.NullString

		err := rows.Scan(
			&step.Step,
			&occurredAt,
			&step.Action,
			&step.Status,
			&summary,
			&step.ElementID, &step.Change, &stepError,
		)
		if err != nil {
			return nil, fmt.Errorf("scan run step: %w", err)
		}

		step.OccurredAt, err = time.Parse(
			time.RFC3339Nano,
			occurredAt,
		)
		if err != nil {
			return nil, fmt.Errorf("parse step occurred_at: %w", err)
		}

		if summary.Valid {
			step.Summary = summary.String
		}

		if stepError.Valid {
			if err := json.Unmarshal([]byte(stepError.String), &step.Error); err != nil {
				return nil, fmt.Errorf("decode step error: %w", err)
			}
		}
		run.Steps = append(run.Steps, step)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate run steps: %w", err)
	}

	// Worker 的 error 是字符串。仅在末步错误确实匹配时补充业务码。
	if run.Status == RunStatusFailed && len(run.Steps) > 0 {
		last := run.Steps[len(run.Steps)-1].Error
		if last != nil && (run.Error == nil || run.Error.Message == last.Message) {
			run.Error = &RunError{Code: last.Code, Message: last.Message}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *SQLiteRunRepository) List(
	ctx context.Context,
) ([]RunListItem, error) {
	const query = `
		SELECT
			run_id,
			goal,
			start_url,
			status,
			created_at
		FROM runs
		WHERE deleted_at IS NULL
		ORDER BY created_at DESC
	`

	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("list runs: %w", err)
	}
	defer rows.Close()

	items := make([]RunListItem, 0)

	for rows.Next() {
		var item RunListItem
		var createdAt string

		if err := rows.Scan(
			&item.RunID,
			&item.Goal,
			&item.StartURL,
			&item.Status,
			&createdAt,
		); err != nil {
			return nil, fmt.Errorf("scan run: %w", err)
		}

		item.CreatedAt, err = time.Parse(time.RFC3339Nano, createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse run created_at: %w", err)
		}

		items = append(items, item)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate runs: %w", err)
	}

	return items, nil
}

func (r *SQLiteRunRepository) DeleteWithOutbox(
	ctx context.Context,
	runID string,
	message *OutboxMessage,
) error {
	if message == nil || message.RunID != runID {
		return fmt.Errorf("cancel outbox message does not match run %s", runID)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete transaction: %w", err)
	}
	defer tx.Rollback()

	now := time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, `
		UPDATE runs
		SET deleted_at = ?, updated_at = ?
		WHERE run_id = ? AND deleted_at IS NULL
	`, now, now, runID)
	if err != nil {
		return fmt.Errorf("delete run: %w", err)
	}

	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check deleted run: %w", err)
	}
	if affected == 0 {
		return ErrRunNotFound
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO outbox (
			message_id, run_id, routing_key, payload, status, created_at
		) VALUES (?, ?, ?, ?, ?, ?)
	`,
		message.MessageID,
		message.RunID,
		message.RoutingKey,
		message.Payload,
		message.Status,
		message.CreatedAt.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("insert cancel outbox message: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete transaction: %w", err)
	}
	return nil
}

func (r *SQLiteRunRepository) UpdateSession(
	ctx context.Context,
	runID string,
	session *Session,
) error {
	const query = `
        UPDATE runs
        SET
            session_id = ?,
            session_status = ?,
            preview_url = ?
        WHERE run_id = ? AND (session_id IS NULL OR session_id = ?)
    `

	result, err := r.db.ExecContext(
		ctx,
		query,
		session.SessionID,
		session.Status,
		session.PreviewURL,
		runID,
		session.SessionID,
	)
	if err != nil {
		return fmt.Errorf("update run session: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("get affected rows: %w", err)
	}

	if rowsAffected == 0 {
		return runWriteConflict(ctx, r.db, runID)
	}

	return nil
}

func (r *SQLiteRunRepository) UpdateStatus(
	ctx context.Context,
	runID string,
	status RunStatus,
) error {

	if status != RunStatusRunning {
		return fmt.Errorf("invalid target status: %s", status)
	}
	// 1. 原子更新：只有 pending 状态才能领取为 running
	const query = `
        UPDATE runs
        SET
            status = ?,
            updated_at = ?
        WHERE run_id = ?
        AND status = ?
		AND deleted_at IS NULL
    `

	result, err := r.db.ExecContext(
		ctx,
		query,
		status,
		time.Now().UTC().Format(time.RFC3339Nano),
		runID,
		RunStatusPending,
	)
	if err != nil {
		return fmt.Errorf("update run status: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("get affected rows: %w", err)
	}

	// 2. 更新成功，直接返回
	if rowsAffected > 0 {
		return nil
	}

	// 3. 更新失败，查询当前状态
	var currentStatus RunStatus
	var deletedAt sql.NullString

	err = r.db.QueryRowContext(
		ctx,
		`SELECT status, deleted_at FROM runs WHERE run_id = ?`,
		runID,
	).Scan(&currentStatus, &deletedAt)

	if errors.Is(err, sql.ErrNoRows) {
		return ErrRunNotFound
	}

	if err != nil {
		return fmt.Errorf("query current run status: %w", err)
	}
	if deletedAt.Valid {
		return ErrRunDeleted
	}

	// 4. 已经是 running，视为重复通知，幂等成功
	if currentStatus == RunStatusRunning || currentStatus == RunStatusPaused {
		return nil
	}
	// 最终结果可能先于 RUNNING 通知到达；迟到的 RUNNING 也应当被确认。
	if isTerminalStatus(currentStatus) {
		return nil
	}

	// 5. 其他状态不允许再次领取
	return ErrExecutionResultConflict
}

func (r *SQLiteRunRepository) UpdateExecutionResult(
	ctx context.Context,
	runID string,
	status RunStatus,
	result string,
	executionError *string,
) error {
	// 1. 只允许写入终态
	if !isTerminalStatus(status) {
		return fmt.Errorf("invalid execution result status: %s", status)
	}

	// 2. 确保 result 是合法 JSON
	// 如果 Python 传来的是 JSON，就保留原始 JSON；
	// 如果传来的是普通文本，就将其序列化为 JSON 字符串。
	resultJSON := []byte(result)
	if !json.Valid(resultJSON) {
		var err error
		resultJSON, err = json.Marshal(result)
		if err != nil {
			return fmt.Errorf("encode execution result: %w", err)
		}
	}

	// 3. 将普通错误字符串转换成 RunError JSON
	var errorJSON any
	if executionError != nil {
		runError := RunError{
			Code:    string(status),
			Message: *executionError,
		}

		encoded, err := json.Marshal(runError)
		if err != nil {
			return fmt.Errorf("encode execution error: %w", err)
		}

		errorJSON = string(encoded)
	}

	// 4. 更新数据库
	const query = `
		UPDATE runs
		SET
			status = ?,
			result = ?,
			error = ?,
			updated_at = ?
		WHERE run_id = ?
		AND (status IN (?, ?, ?) OR (status = 'blocked' AND EXISTS (SELECT 1 FROM run_waits w WHERE w.run_id=runs.run_id)) OR (status='canceled' AND result IS NULL AND ?='canceled'))
		AND deleted_at IS NULL
	`

	res, err := r.db.ExecContext(
		ctx,
		query,
		status,
		string(resultJSON),
		errorJSON,
		time.Now().UTC().Format(time.RFC3339Nano),
		runID,
		RunStatusRunning,
		RunStatusPending,
		RunStatusPaused,
		status,
	)
	if err != nil {
		return fmt.Errorf("update execution result: %w", err)
	}

	// 5. 检查是否真的更新了记录
	rowsAffected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("get affected rows: %w", err)
	}

	if rowsAffected == 0 {
		var currentStatus RunStatus
		var currentResult sql.NullString
		var currentError sql.NullString
		var deletedAt sql.NullString

		err := r.db.QueryRowContext(
			ctx,
			`SELECT status, result, error, deleted_at FROM runs WHERE run_id = ?`,
			runID,
		).Scan(
			&currentStatus,
			&currentResult,
			&currentError,
			&deletedAt,
		)

		// Run 不存在
		if errors.Is(err, sql.ErrNoRows) {
			return ErrRunNotFound
		}

		// 查询数据库失败
		if err != nil {
			return fmt.Errorf("query current run result: %w", err)
		}
		if deletedAt.Valid {
			return ErrRunDeleted
		}

		// 已经保存了完全相同的终态结果，视为幂等成功
		if currentStatus == status &&
			currentResult.Valid &&
			currentResult.String == string(resultJSON) &&
			nullableStringEqual(currentError, errorJSON) {
			return nil
		}

		// 状态或结果不一致
		return ErrExecutionResultConflict
	}

	return nil
}

func (r *SQLiteRunRepository) GetPendingMessages(
	ctx context.Context,
	limit int,
) ([]OutboxMessage, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("invalid limit: %d", limit)
	}

	const query = `
		SELECT
			message_id,
			run_id,
			routing_key,
			payload,
			status,
			attempts,
			last_error,
			created_at,
			published_at
		FROM outbox
		WHERE status = ?
		ORDER BY created_at ASC
		LIMIT ?
	`

	rows, err := r.db.QueryContext(
		ctx,
		query,
		OutboxStatusPending,
		limit,
	)
	if err != nil {
		return nil, fmt.Errorf("query pending outbox messages: %w", err)
	}
	defer rows.Close()

	messages := make([]OutboxMessage, 0)

	for rows.Next() {
		var message OutboxMessage
		var lastError sql.NullString
		var createdAt string
		var publishedAt sql.NullString

		err := rows.Scan(
			&message.MessageID,
			&message.RunID,
			&message.RoutingKey,
			&message.Payload,
			&message.Status,
			&message.Attempts,
			&lastError,
			&createdAt,
			&publishedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scan outbox message: %w", err)
		}

		if lastError.Valid {
			message.LastError = &lastError.String
		}

		message.CreatedAt, err = time.Parse(
			time.RFC3339Nano,
			createdAt,
		)
		if err != nil {
			return nil, fmt.Errorf("parse outbox created_at: %w", err)
		}

		if publishedAt.Valid {
			parsedTime, err := time.Parse(
				time.RFC3339Nano,
				publishedAt.String,
			)
			if err != nil {
				return nil, fmt.Errorf("parse outbox published_at: %w", err)
			}

			message.PublishedAt = &parsedTime
		}

		messages = append(messages, message)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate outbox messages: %w", err)
	}

	return messages, nil
}

func (r *SQLiteRunRepository) MarkPublished(
	ctx context.Context,
	messageID string,
) error {

	const query = `
        UPDATE outbox
        SET
            status = ?,
            published_at = ?
        WHERE message_id = ?
        AND status = ?
    `

	result, err := r.db.ExecContext(
		ctx,
		query,
		OutboxStatusPublished,
		time.Now().UTC().Format(time.RFC3339Nano),
		messageID,
		OutboxStatusPending,
	)
	if err != nil {
		return fmt.Errorf("mark outbox message published: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("get affected rows: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf(
			"outbox message %s not found or not pending",
			messageID,
		)
	}

	return nil
}

func (r *SQLiteRunRepository) RecordPublishFailure(
	ctx context.Context,
	messageID string,
	publishErr error,
) error {

	if publishErr == nil {
		return fmt.Errorf("publish error cannot be nil")
	}

	const query = `
        UPDATE outbox
        SET
            attempts = attempts + 1,
            last_error = ?
        WHERE message_id = ?
        AND status = ?
    `

	result, err := r.db.ExecContext(
		ctx,
		query,
		publishErr.Error(),
		messageID,
		OutboxStatusPending,
	)
	if err != nil {
		return fmt.Errorf("record outbox publish failure: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("get affected rows: %w", err)
	}

	if rowsAffected == 0 {
		return fmt.Errorf(
			"outbox message %s not found or not pending",
			messageID,
		)
	}

	return nil
}

func isTerminalStatus(status RunStatus) bool {
	switch status {
	case RunStatusSucceeded,
		RunStatusFailed,
		RunStatusBlocked,
		RunStatusCanceled:
		return true
	default:
		return false
	}
}

func nullableStringEqual(
	current sql.NullString,
	expected any,
) bool {
	if expected == nil {
		return !current.Valid
	}

	expectedString, ok := expected.(string)
	if !ok {
		return false
	}

	return current.Valid && current.String == expectedString
}

func isSQLiteTemporaryError(err error) bool {
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) {
		return false
	}

	// SQLite 扩展错误码的低 8 位是主错误码。
	code := sqliteErr.Code() & 0xff

	return code == sqliteCodeBusy || code == sqliteCodeLocked
}
