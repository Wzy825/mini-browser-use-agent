package runs

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image/jpeg"
	"net/url"
	"strings"
	"time"

	"minibrowser/backend/internal/evaluation"
)

var ErrScreenshotNotFound = errors.New("screenshot not found")

// SaveFailureScreenshot 同一失败步只归档一次，索引和图片一起提交，不覆盖已有证据。
func (r *SQLiteRunRepository) SaveFailureScreenshot(ctx context.Context, id, sid string, step int, data []byte) error {
	if len(data) > 4<<20 {
		return errors.New("screenshot exceeds 4 MiB")
	}
	if _, err := jpeg.DecodeConfig(bytes.NewReader(data)); err != nil {
		return fmt.Errorf("invalid screenshot: %w", err)
	}
	ref := fmt.Sprintf("/api/runs/%s/artifacts/screenshots/%d", url.PathEscape(id), step)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var assetID int64
	err = tx.QueryRowContext(ctx, `INSERT INTO run_assets(run_id,step,kind,ref)
 SELECT s.run_id,s.step,'screenshot',? FROM run_steps s JOIN runs r USING(run_id)
 WHERE s.run_id=? AND r.session_id=? AND s.step=? AND s.status='failed'
 AND NOT EXISTS (SELECT 1 FROM run_assets a WHERE a.run_id=s.run_id AND a.step=s.step AND a.kind='screenshot')
 RETURNING id`, ref, id, sid, step).Scan(&assetID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrExecutionResultConflict
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO run_screenshots(asset_id,jpeg) VALUES (?,?)", assetID, data); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *SQLiteRunRepository) FailureScreenshot(ctx context.Context, id string, step int) ([]byte, error) {
	var data []byte
	err := r.db.QueryRowContext(ctx, `SELECT jpeg FROM run_screenshots
 JOIN run_assets ON asset_id=id WHERE run_id=? AND step=? AND kind='screenshot'`, id, step).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrScreenshotNotFound
	}
	return data, err
}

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
