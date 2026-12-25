package runs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"minibrowser/backend/internal/agent"
)

func (s *RunService) RequestControl(ctx context.Context, runID string, action agent.ControlAction) (string, error) {
	return s.requestDecision(ctx, runID, action, nil, nil)
}

func (s *RunService) requestDecision(ctx context.Context, runID string, action agent.ControlAction, approvalID, reason *string) (string, error) {
	id, err := generateMessageID()
	if err != nil {
		return "", err
	}
	req := agent.AgentControlRequest{MessageID: id, RunID: runID, Action: action, ApprovalID: approvalID, Reason: reason, Timestamp: time.Now().UTC()}
	repo, ok := s.repo.(interface {
		EnqueueControl(context.Context, agent.AgentControlRequest) (string, error)
	})
	if !ok {
		return "", errors.New("control repository unavailable")
	}
	return repo.EnqueueControl(ctx, req)
}

func allowsControl(status RunStatus, wait string, action agent.ControlAction) bool {
	switch action {
	case agent.ControlActionStop:
		return status == RunStatusPending || status == RunStatusRunning || status == RunStatusPaused || status == RunStatusBlocked && wait != ""
	case agent.ControlActionPause:
		return status == RunStatusRunning
	case agent.ControlActionResume:
		return status == RunStatusPaused && wait == ""
	case agent.ControlActionTakeover:
		return status == RunStatusRunning || status == RunStatusPaused && wait == "" || status == RunStatusBlocked && wait == "human"
	case agent.ControlActionRelease:
		return status == RunStatusPaused && wait == "takeover"
	case agent.ControlActionApprove, agent.ControlActionReject:
		return status == RunStatusBlocked && wait == "approval"
	}
	return false
}

func (r *SQLiteRunRepository) EnqueueControl(ctx context.Context, req agent.AgentControlRequest) (string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var status RunStatus
	var wait, approval string
	err = tx.QueryRowContext(ctx, `SELECT status,COALESCE(kind,''),COALESCE(approval_id,'') FROM runs LEFT JOIN run_waits USING(run_id) WHERE run_id=? AND deleted_at IS NULL`, req.RunID).Scan(&status, &wait, &approval)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrRunNotFound
	}
	if err != nil {
		return "", err
	}
	if req.ApprovalID != nil {
		var prior agent.ControlAction
		var id string
		err = tx.QueryRowContext(ctx, "SELECT decision,message_id FROM run_approval_decisions WHERE run_id=? AND approval_id=?", req.RunID, *req.ApprovalID).Scan(&prior, &id)
		if err == nil && prior == req.Action {
			return id, nil
		}
		if err == nil {
			return "", ErrExecutionResultConflict
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	if !allowsControl(status, wait, req.Action) {
		return "", ErrExecutionResultConflict
	}
	if req.Action == agent.ControlActionApprove || req.Action == agent.ControlActionReject {
		if req.ApprovalID == nil || approval == "" || approval != *req.ApprovalID {
			return "", ErrExecutionResultConflict
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO run_approval_decisions VALUES(?,?,?,?)", req.RunID, approval, req.Action, req.MessageID)
		if err != nil {
			return "", err
		}
	}
	res, err := tx.ExecContext(ctx, "INSERT INTO pending_run_control(run_id,message_id,action) VALUES(?,?,?) ON CONFLICT(run_id) DO NOTHING", req.RunID, req.MessageID, req.Action)
	if err != nil {
		return "", err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", ErrExecutionResultConflict
	}
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO outbox(message_id,run_id,routing_key,payload,created_at) VALUES(?,?,'agent.control',?,?)", req.MessageID, req.RunID, string(body), req.Timestamp.Format(time.RFC3339Nano))
	if err != nil {
		return "", err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM run_control_errors WHERE run_id=?", req.RunID)
	if err != nil {
		return "", err
	}
	return req.MessageID, tx.Commit()
}

func readControlDetail(ctx context.Context, tx *sql.Tx, run *Run) error {
	var kind, approval, action, description, request, reason *string
	err := tx.QueryRowContext(ctx, `SELECT w.kind,w.approval_id,w.action,w.description,p.action,e.request_id,e.reason,COALESCE(cfg.workflow_id,''),COALESCE(cfg.profile_id,''),COALESCE(cfg.confirm_sensitive,0)
 FROM runs r LEFT JOIN run_waits w USING(run_id) LEFT JOIN pending_run_control p USING(run_id)
 LEFT JOIN run_control_errors e USING(run_id) LEFT JOIN run_configs cfg USING(run_id) WHERE r.run_id=?`, run.RunID).Scan(&kind, &approval, &action, &description, &run.PendingAction, &request, &reason, &run.WorkflowID, &run.ProfileID, &run.ConfirmSensitive)
	if err != nil {
		return err
	}
	run.WaitReason = kind
	run.ControlOwner = "none"
	if run.Status == RunStatusRunning {
		run.ControlOwner = "agent"
	}
	if kind != nil && *kind == "takeover" {
		run.ControlOwner = "human"

		run.CanControl = run.Status == RunStatusPaused &&
			run.PendingAction == nil
	}
	if approval != nil && action != nil && description != nil {
		run.Approval = &Approval{*approval, *action, *description, "pending"}
	}
	if request != nil && reason != nil {
		run.ControlError = &ControlError{*request, *reason}
	}
	return nil
}

// IsLiveSession checks the persisted binding before renewing browser idle time.
func (r *SQLiteRunRepository) IsLiveSession(ctx context.Context, runID, sessionID string) (bool, error) {
	var ok bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs WHERE run_id=? AND session_id=?
 AND deleted_at IS NULL AND result IS NULL AND status IN ('pending','running','paused','blocked'))`, runID, sessionID).Scan(&ok)
	return ok, err
}

// CanTakeoverSession is the run-side gate for the browser's WS lease grant.
// The browser must also verify its connection owner and drain outstanding input.
func (r *SQLiteRunRepository) CanTakeoverSession(ctx context.Context, runID, sessionID string) (bool, error) {
	var ok bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM runs JOIN run_waits USING(run_id)
 WHERE run_id=? AND session_id=? AND status='paused' AND kind='takeover' AND deleted_at IS NULL
 AND NOT EXISTS(SELECT 1 FROM pending_run_control p WHERE p.run_id=runs.run_id))`, runID, sessionID).Scan(&ok)
	return ok, err
}
