package runs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

type SQLiteRunRepository struct {
	db *sql.DB
}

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
			created_at
		FROM runs
		WHERE run_id = ?
	`

	var run Run

	var sessionID sql.NullString
	var sessionStatus sql.NullString
	var previewURL sql.NullString
	var createdAt  string
	var resultJSON sql.NullString
	var errorJSON sql.NullString

	err := r.db.QueryRowContext(ctx, query, runID).Scan(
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
	)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRunNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("get run: %w", err)
	}

	// 处理 Session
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
            summary
        FROM run_steps
        WHERE run_id = ?
        ORDER BY step ASC
    `

	rows, err := r.db.QueryContext(ctx, stepsQuery, runID)
	if err != nil {
		return nil, fmt.Errorf("get run steps: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var step Step
		var occurredAt string
		var summary sql.NullString

		err := rows.Scan(
			&step.Step,
			&occurredAt,
			&step.Action,
			&step.Status,
			&summary,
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

		run.Steps = append(run.Steps, step)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate run steps: %w", err)
	}

	return &run, nil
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
        WHERE run_id = ?
    `

    result, err := r.db.ExecContext(
        ctx,
        query,
        session.SessionID,
        session.Status,
        session.PreviewURL,
        runID,
    )
    if err != nil {
        return fmt.Errorf("update run session: %w", err)
    }

    rowsAffected, err := result.RowsAffected()
    if err != nil {
        return fmt.Errorf("get affected rows: %w", err)
    }

    if rowsAffected == 0 {
        return ErrRunNotFound
    }

    return nil
}

func (r *SQLiteRunRepository) UpdateStatus(
	ctx context.Context,
	runID string,
	status RunStatus,
) error {
	const query = `
		UPDATE runs
		SET
			status = ?,
			updated_at = ?
		WHERE run_id = ?
	`

	result, err := r.db.ExecContext(
		ctx,
		query,
		status,
		time.Now().UTC().Format(time.RFC3339Nano),
		runID,
	)

	if err != nil {
		return fmt.Errorf("update run status: %w", err)
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("get affected rows: %w", err)
	}

	if rowsAffected == 0 {
		return ErrRunNotFound
	}
	return nil
}