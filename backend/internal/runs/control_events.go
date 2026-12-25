package runs

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"minibrowser/backend/internal/agent"
)

func invalidEvent(msg string) error { return fmt.Errorf("%w: %s", agent.ErrPermanentResult, msg) }

func (r *SQLiteRunRepository) ApplyControlEvent(ctx context.Context, event agent.AgentControlEvent) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "INSERT INTO run_control_events(message_id,run_id,event) VALUES(?,?,?) ON CONFLICT(message_id) DO NOTHING", event.MessageID, event.RunID, event.Event)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		var runID, kind string
		if err = tx.QueryRowContext(ctx, "SELECT run_id,event FROM run_control_events WHERE message_id=?", event.MessageID).Scan(&runID, &kind); err != nil {
			return err
		}
		if runID != event.RunID || kind != string(event.Event) {
			return ErrExecutionResultConflict
		}
		return tx.Commit()
	}
	var status RunStatus
	var finished bool
	err = tx.QueryRowContext(ctx, "SELECT status, result IS NOT NULL OR deleted_at IS NOT NULL FROM runs WHERE run_id=?", event.RunID).Scan(&status, &finished)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrRunNotFound
	}
	if err != nil {
		return err
	}
	if finished || status == RunStatusCanceled {
		return tx.Commit()
	}
	next := status
	if event.RequestID == nil {
		var wait string
		switch event.Event {
		case agent.ControlEventApprovalRequired:
			if event.ApprovalID == nil || *event.ApprovalID == "" || event.Description == nil || event.Action == "" {
				return invalidEvent("incomplete approval")
			}
			wait = "approval"
		case agent.ControlEventWaitHuman:
			wait = "human"
		default:
			return invalidEvent("missing request id")
		}
		if status != RunStatusPending && status != RunStatusRunning {
			return ErrExecutionResultConflict
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO run_waits(run_id,kind,approval_id,action,description) VALUES(?,?,?,?,?)", event.RunID, wait, event.ApprovalID, event.Action, event.Description)
		next = RunStatusBlocked
	} else {
		var action agent.ControlAction
		err = tx.QueryRowContext(ctx, "SELECT action FROM pending_run_control WHERE run_id=? AND message_id=?", event.RunID, *event.RequestID).Scan(&action)
		if errors.Is(err, sql.ErrNoRows) {
			return invalidEvent("unknown request id")
		}
		if err != nil {
			return err
		}
		switch event.Event {
		case agent.ControlEventRejected:
			reason := "worker rejected control"
			if event.Reason != nil {
				reason = *event.Reason
			}
			_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO run_control_errors VALUES(?,?,?)", event.RunID, *event.RequestID, reason)
			if err == nil {
				_, err = tx.ExecContext(ctx, "DELETE FROM run_approval_decisions WHERE message_id=?", *event.RequestID)
			}
		case agent.ControlEventPaused:
			if action != agent.ControlActionPause && action != agent.ControlActionTakeover {
				return invalidEvent("unexpected pause")
			}
			next = RunStatusPaused
			if action == agent.ControlActionTakeover {
				_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO run_waits(run_id,kind) VALUES(?,'takeover')", event.RunID)
			}
		case agent.ControlEventResumed:
			switch action {
			case agent.ControlActionRelease, agent.ControlActionResume:
			case agent.ControlActionApprove, agent.ControlActionReject:
				var id string
				if err = tx.QueryRowContext(ctx, "SELECT approval_id FROM run_approval_decisions WHERE message_id=?", *event.RequestID).Scan(&id); err != nil {
					return err
				}
				if event.ApprovalID == nil || *event.ApprovalID != id {
					return invalidEvent("approval mismatch")
				}
			default:
				return invalidEvent("unexpected resume")
			}
			next = RunStatusRunning
			_, err = tx.ExecContext(ctx, "DELETE FROM run_waits WHERE run_id=?", event.RunID)
		case agent.ControlEventStopped:
			if action != agent.ControlActionStop {
				return invalidEvent("unexpected stop")
			}
			if status == RunStatusPending {
				next = RunStatusCanceled
			}
		default:
			return invalidEvent("unsupported control event")
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, "DELETE FROM pending_run_control WHERE run_id=? AND message_id=?", event.RunID, *event.RequestID)
		}
	}
	if err != nil {
		return err
	}
	if next != status {
		_, err = tx.ExecContext(ctx, "UPDATE runs SET status=?,updated_at=? WHERE run_id=?", next, time.Now().UTC().Format(time.RFC3339Nano), event.RunID)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
