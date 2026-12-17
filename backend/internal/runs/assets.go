package runs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"minibrowser/backend/internal/evaluation"
)

// 仅接收生产方提供的公开资源地址，不把本地路径或带凭据的 URL 返回给前端。
// 可读性由文件服务保证，评测服务不会主动请求外部地址。
func validAssetRef(ref string) bool {
	u, err := url.Parse(ref)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Contains(u.Path, "\\") {
		return false
	}
	if u.Scheme == "" {
		return u.Host == "" && strings.HasPrefix(ref, "/") && !strings.HasPrefix(u.Path, "//")
	}
	return (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != ""
}

func (r *SQLiteRunRepository) RegisterStepArtifact(ctx context.Context, id, sid string, step int, kind evaluation.ArtifactKind, ref string) error {
	if step < 1 || (kind != evaluation.ArtifactScreenshot && kind != evaluation.ArtifactDownload) || !validAssetRef(ref) {
		return errors.New("invalid step artifact")
	}
	res, err := r.db.ExecContext(ctx, `INSERT INTO run_assets(run_id,step,kind,ref)
 SELECT run_id,step,?,? FROM runs JOIN run_steps USING(run_id)
 WHERE run_id=? AND session_id=? AND step=?
 ON CONFLICT(run_id,step,kind,ref) DO UPDATE SET ref=excluded.ref`, kind, ref, id, sid, step)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrExecutionResultConflict
	}
	return nil
}

// RegisterRecording 在录像完成时由生产方调用，StartedAt 必须是真实录制起点。
func (r *SQLiteRunRepository) RegisterRecording(ctx context.Context, id, sid string, rec evaluation.Recording) error {
	if !validAssetRef(rec.Ref) || rec.StartedAt.IsZero() {
		return errors.New("invalid recording")
	}
	res, err := r.db.ExecContext(ctx, `INSERT INTO run_assets(run_id,kind,ref,started_at)
 SELECT run_id,'recording',?,? FROM runs WHERE run_id=? AND session_id=?
 ON CONFLICT DO NOTHING`, rec.Ref, rec.StartedAt.UTC().Format(time.RFC3339Nano), id, sid)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrExecutionResultConflict
	}
	return nil
}

func (r *SQLiteRunRepository) loadAssets(ctx context.Context, view *evaluation.RunSnapshot, sid string) error {
	rows, err := r.db.QueryContext(ctx, `SELECT id,COALESCE(step,0),kind,ref,started_at FROM run_assets WHERE run_id=? ORDER BY id`, view.RunID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var a evaluation.Artifact
		var id int64
		var start sql.NullString
		if err := rows.Scan(&id, &a.StepNo, &a.Kind, &a.SourceRef, &start); err != nil {
			return err
		}
		if a.Kind == "recording" {
			at, err := time.Parse(time.RFC3339Nano, start.String)
			if err != nil {
				return err
			}
			view.Recording = evaluation.Recording{Ref: a.SourceRef, StartedAt: at}
			continue
		}
		a.ID = fmt.Sprintf("artifact_%d", id)
		a.RunID = view.RunID
		a.SessionID = sid
		view.Artifacts = append(view.Artifacts, a)
	}
	return rows.Err()
}
