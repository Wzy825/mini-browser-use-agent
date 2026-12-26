package runs

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"minibrowser/backend/internal/evaluation"
)

// EvaluationHistory 一次只读查询获取同一快照。取标题的规则与 EvaluationSnapshot 一致，
// 只取最后一步的错误，避免把已恢复的重试计入失败或逐条读取产物。
func (r *SQLiteRunRepository) EvaluationHistory(ctx context.Context) ([]evaluation.HistoryItem, error) {
	const query = `
 SELECT r.run_id, r.goal, r.status, w.kind, r.created_at, t.started_at, r.updated_at,
        COALESCE(e.expected_title,''),
        COALESCE((SELECT s.summary FROM run_steps s
          LEFT JOIN run_step_details d USING(run_id,step)
          WHERE s.run_id=r.run_id AND s.status='succeeded'
            AND (s.action='observe' OR COALESCE(d.page_change,'')<>'')
          ORDER BY s.step DESC LIMIT 1),''),
        COALESCE(last.status,''), COALESCE(last.action,''), detail.step_error
 FROM runs r
 LEFT JOIN run_waits w USING(run_id)
 LEFT JOIN run_execution_starts t USING(run_id)
 LEFT JOIN run_expectations e USING(run_id)
 LEFT JOIN run_steps last ON last.run_id=r.run_id AND last.step=(
   SELECT MAX(step) FROM run_steps WHERE run_id=r.run_id)
 LEFT JOIN run_step_details detail ON detail.run_id=r.run_id AND detail.step=last.step
 WHERE r.deleted_at IS NULL`
	rows, err := r.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]evaluation.HistoryItem, 0)
	for rows.Next() {
		var c evaluation.TitleCase
		var goal, created string
		var started, updated *string
		var problem sql.NullString
		var last evaluation.StepEvent
		if err := rows.Scan(&c.RunID, &goal, &c.Status, &c.WaitReason, &created, &started, &updated,
			&c.Expected, &c.Actual, &last.Status, &last.Action, &problem); err != nil {
			return nil, err
		}
		last.RunID = c.RunID
		if problem.Valid {
			if err := json.Unmarshal([]byte(problem.String), &last.Error); err != nil {
				return nil, fmt.Errorf("decode last step: %w", err)
			}
		}
		item := c.HistoryItem(last)
		at, err := time.Parse(time.RFC3339Nano, created)
		if err != nil {
			return nil, fmt.Errorf("parse created_at: %w", err)
		}
		item.Goal, item.CreatedAt = goal, &at
		item.DurationMS, err = executionDuration(c, at, started, updated)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// RFC3339Nano 的小数位长度不固定，按实际时间排序。
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.CreatedAt.Equal(*b.CreatedAt) {
			return a.RunID < b.RunID
		}
		return a.CreatedAt.After(*b.CreatedAt)
	})
	return items, nil
}

// 从首次领取到最终结束，不含排队。缺少起点或时间倒置时不能用 0 代替。
func executionDuration(c evaluation.TitleCase, created time.Time, started, updated *string) (*int64, error) {
	if started == nil || updated == nil || c.ActiveWait() != "" || !isTerminalStatus(RunStatus(c.Status)) {
		return nil, nil
	}
	begin, err := time.Parse(time.RFC3339Nano, *started)
	if err != nil {
		return nil, fmt.Errorf("parse started_at: %w", err)
	}
	end, err := time.Parse(time.RFC3339Nano, *updated)
	if err != nil {
		return nil, fmt.Errorf("parse updated_at: %w", err)
	}
	if begin.Before(created) || end.Before(begin) {
		return nil, nil
	}
	ms := end.Sub(begin).Milliseconds()
	return &ms, nil
}
