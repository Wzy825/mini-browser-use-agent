package server

import (
	"context"
	"errors"
	"time"

	"minibrowser/backend/internal/browser"
	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"
)

func (d Deps) checkSessionRun(ctx context.Context, id string) error {
	run, err := d.History.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if run.Status != runs.RunStatusRunning && run.Status != runs.RunStatusPending {
		return runs.ErrExecutionResultConflict
	}
	return nil
}

func (d Deps) bindSession(ctx context.Context, id string, s *browser.Session, step int) error {
	if s.State() != browser.SessionRunning {
		return runs.ErrExecutionResultConflict
	}
	return d.History.BindSession(ctx, id, runs.Session{SessionID: s.ID, Status: "ready"}, step)
}

// 浏览器已执行，客户端断开也必须尝试保存回执。
func (d Deps) recordAction(ctx context.Context, sessionID string, req browser.ActReq, resp browser.ActResp, at time.Time) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if resp.SessionID != sessionID || resp.RunID != req.RunID || resp.StepNo != req.StepNo {
		return errors.New("browser receipt does not match request")
	}
	ev, err := resp.ToStepEvent(at, req.Action, "", resp.Title, "")
	if err != nil {
		return err
	}
	step := evaluation.StepEvent{
		RunID: ev.RunID, SessionID: ev.SessionID, StepNo: ev.StepNo, OccurredAt: at,
		Action: ev.Action, ElementID: ev.ElementID, Change: ev.Change, Status: ev.Status, Observation: ev.Observation,
	}
	if ev.Error != nil {
		step.Error = &evaluation.StepError{Code: ev.Error.Code, Message: ev.Error.Message, Retryable: ev.Error.Retryable}
	}
	if err := d.History.CompleteStep(ctx, step); err != nil {
		return err
	}
	for _, a := range ev.Artifacts {
		if a.StepNo != 0 && a.StepNo != step.StepNo {
			return errors.New("artifact step mismatch")
		}
		if err := d.History.RegisterStepArtifact(ctx, step.RunID, sessionID, step.StepNo, evaluation.ArtifactKind(a.Type), a.Ref); err != nil {
			return err
		}
	}
	return nil
}

// 仅记录独立的 /observe。open、click 的内部观察已随动作记录，共用该动作的步号。
func (d Deps) recordObservation(ctx context.Context, sid string, req browser.ObserveReq, snap *browser.PageSnapshot, observeErr error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()

	step := evaluation.StepEvent{
		RunID: req.RunID, SessionID: sid, StepNo: req.StepNo,
		OccurredAt: time.Now().UTC(), Action: "observe", Status: browser.EventSucceeded,
	}
	switch {
	case errors.Is(observeErr, context.DeadlineExceeded):
		step.Error = &evaluation.StepError{Code: browser.ErrTimeout, Message: "读取页面超时", Retryable: browser.Retryable(browser.ErrTimeout)}
	case observeErr != nil:
		step.Error = &evaluation.StepError{Code: "INTERNAL", Message: "读取页面失败"}
		var ce *browser.CodeError
		if errors.As(observeErr, &ce) {
			step.Error = &evaluation.StepError{
				Code: ce.Code, Message: ce.Message, Retryable: browser.Retryable(ce.Code),
			}
		}
	case snap == nil || snap.SessionID != sid || snap.StepNo != req.StepNo:
		return errors.New("observation does not match request")
	case snap.Error != nil:
		e := snap.Error
		step.Error = &evaluation.StepError{Code: e.Code, Message: e.Message, Retryable: e.Retryable}
	default:
		step.Observation = snap.Title
	}
	if step.Error != nil {
		step.Status = browser.EventFailed
	}
	return d.History.CompleteStep(ctx, step)
}
