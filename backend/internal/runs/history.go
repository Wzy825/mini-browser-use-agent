package runs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"minibrowser/backend/internal/evaluation"
)

// 拒绝更新时区分不存在的运行和已有运行的状态冲突。
func runWriteConflict(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id string) error {
	var exists int
	err := db.QueryRowContext(ctx, "SELECT 1 FROM runs WHERE run_id=?", id).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRunNotFound
	}
	if err != nil {
		return err
	}
	return ErrExecutionResultConflict
}

// BindSession 允许同一会话服务多个运行，但一个运行不能被另一会话接管。
// step 为 0 时只绑定会话，否则在同一事务占用步号，防止重试重复点击。
func (r *SQLiteRunRepository) BindSession(ctx context.Context, id string, session Session, step int) error {
	if id == "" || session.SessionID == "" || step < 0 || step > math.MaxInt32 {
		return ErrExecutionResultConflict
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE runs SET session_id=?, session_status=?, preview_url=COALESCE(NULLIF(?,''),preview_url)
 WHERE run_id=? AND status IN ('pending','running') AND (session_id IS NULL OR session_id=?)`,
		session.SessionID, session.Status, session.PreviewURL, id, session.SessionID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return runWriteConflict(ctx, tx, id)
	}
	if step != 0 {
		res, err = tx.ExecContext(ctx, `INSERT INTO run_step_details(run_id, step)
    SELECT ?, ? WHERE NOT EXISTS (SELECT 1 FROM run_steps WHERE run_id=? AND step=?)
    ON CONFLICT(run_id,step) DO NOTHING`, id, step, id, step)
		if err != nil {
			return err
		}
		count, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			return ErrExecutionResultConflict
		}
	}
	return tx.Commit()
}

// CompleteStep 仅接受已占用且属于当前会话的步号，步骤与错误信息原子写入。
func (r *SQLiteRunRepository) CompleteStep(ctx context.Context, e evaluation.StepEvent) error {
	if e.OccurredAt.IsZero() || e.Action == "" || (e.Status != "succeeded" && e.Status != "failed") || (e.Status == "failed") != (e.Error != nil) {
		return fmt.Errorf("invalid step event")
	}
	summary := e.Observation
	var problem any
	if e.Error != nil {
		b, err := json.Marshal(e.Error)
		if err != nil {
			return err
		}
		problem = string(b)
		summary = e.Error.Message
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO run_steps(run_id,step,occurred_at,action,status,summary)
 SELECT run_id,step,?,?,?,? FROM run_step_details JOIN runs USING(run_id)
 WHERE run_id=? AND step=? AND session_id=? AND status IN ('pending','running')
 ON CONFLICT(run_id,step) DO NOTHING`, e.OccurredAt.UTC().Format(time.RFC3339Nano), e.Action, e.Status, summary, e.RunID, e.StepNo, e.SessionID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrExecutionResultConflict
	}
	if _, err := tx.ExecContext(ctx, `UPDATE run_step_details SET element_id=?,page_change=?,step_error=?
 WHERE run_id=? AND step=?`, e.ElementID, e.Change, problem, e.RunID, e.StepNo); err != nil {
		return err
	}
	return tx.Commit()
}

// EvaluationSnapshot 与 GET /runs 共用一次一致性读取，不从 Agent 的自由文本推断页面标题。
func (r *SQLiteRunRepository) EvaluationSnapshot(ctx context.Context, id string) (evaluation.RunSnapshot, error) {
	run, err := r.GetByID(ctx, id)
	if err != nil {
		return evaluation.RunSnapshot{}, err
	}
	view := evaluation.RunSnapshot{
		TitleCase: evaluation.TitleCase{RunID: id, Status: string(run.Status), WaitReason: run.WaitReason, Expected: run.ExpectedTitle},
		Steps:     make([]evaluation.StepEvent, 0, len(run.Steps)), Artifacts: []evaluation.Artifact{},
	}
	view.DurationMS, err = executionDuration(view.TitleCase, run.CreatedAt, run.startedAt, run.updatedAt)
	if err != nil {
		return evaluation.RunSnapshot{}, err
	}
	if run.Error != nil {
		view.Failure = run.Error.Message
	}
	for _, s := range run.Steps {
		event := evaluation.StepEvent{RunID: id, StepNo: s.Step, OccurredAt: s.OccurredAt, Action: s.Action,
			ElementID: s.ElementID, Change: s.Change, Status: s.Status, Error: s.Error}
		if run.Session != nil {
			event.SessionID = run.Session.SessionID
		}
		if s.Error == nil {
			event.Observation = s.Summary
		}
		if s.Status == "succeeded" && (s.Action == "observe" || s.Change != "") {
			view.Actual = s.Summary
		}
		view.Steps = append(view.Steps, event)
	}
	if run.Session != nil {
		if err := r.loadAssets(ctx, &view, run.Session.SessionID); err != nil {
			return evaluation.RunSnapshot{}, err
		}
	}
	return view, nil
}
