package server

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"minibrowser/backend/internal/evaluation"
	"minibrowser/backend/internal/runs"
)

type runSource interface {
	Snapshot(runID string) (evaluation.RunSnapshot, bool)
	HistoryItems() []evaluation.HistoryItem
}

type runLookup func(context.Context, string) (evaluation.RunSnapshot, error)
type historyLookup func(context.Context) ([]evaluation.HistoryItem, error)

func memoryLookup(source runSource) (runLookup, historyLookup) {
	return func(_ context.Context, id string) (evaluation.RunSnapshot, error) {
			run, ok := source.Snapshot(id)
			if !ok {
				return run, runs.ErrRunNotFound
			}
			return run, nil
		}, func(context.Context) ([]evaluation.HistoryItem, error) {
			return source.HistoryItems(), nil
		}
}

func overview(history historyLookup) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items, err := history(r.Context())
		if err != nil {
			writeHistoryError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		writeJSON(w, http.StatusOK, evaluation.Summarize(items))
	}
}

func withRun(source runLookup, handle func(http.ResponseWriter, *http.Request, evaluation.RunSnapshot)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		run, err := source(r.Context(), r.PathValue("runId"))
		if err != nil {
			writeHistoryError(w, err)
			return
		}
		handle(w, r, run)
	}
}

func writeHistoryError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, runs.ErrRunNotFound):
		writeError(w, http.StatusNotFound, "RUN_NOT_FOUND", "运行不存在")
	case errors.Is(err, runs.ErrExecutionResultConflict):
		writeError(w, http.StatusConflict, "RUN_CONFLICT", "运行状态、会话或步号冲突")
	default:
		log.Printf("run history: %v", err)
		writeError(w, http.StatusInternalServerError, "RUN_HISTORY_ERROR", "运行记录读写失败")
	}
}

func timeline(w http.ResponseWriter, _ *http.Request, run evaluation.RunSnapshot) {
	writeJSON(w, http.StatusOK, map[string]any{
		"run_id": run.RunID,
		"steps":  run.Steps,
	})
}

func listArtifacts(w http.ResponseWriter, _ *http.Request, run evaluation.RunSnapshot) {
	writeJSON(w, http.StatusOK, map[string]any{
		"run_id":    run.RunID,
		"artifacts": run.Artifacts,
	})
}

func replay(w http.ResponseWriter, r *http.Request, run evaluation.RunSnapshot) {
	query, queryErr := url.ParseQuery(r.URL.RawQuery)
	step, err := strconv.ParseUint(query.Get("step_no"), 10, 31)
	if queryErr != nil || len(query["step_no"]) != 1 || err != nil || step == 0 {
		writeError(w, http.StatusBadRequest, "INVALID_STEP_NO", "请提供一个正整数 step_no")
		return
	}
	position, err := run.Recording.Locate(run.RunID, int(step), run.Steps)
	if errors.Is(err, evaluation.ErrReplayNotFound) {
		writeError(w, http.StatusNotFound, "REPLAY_NOT_FOUND", "录像或步骤不存在")
		return
	}
	if err != nil {
		log.Printf("locate replay: %v", err)
		writeError(w, http.StatusInternalServerError, "INVALID_REPLAY_DATA", "录像或步骤时间异常")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"run_id":        run.RunID,
		"step_no":       step,
		"recording_ref": position.RecordingRef,
		"offset_ms":     position.OffsetMS,
	})
}

func evaluate(w http.ResponseWriter, _ *http.Request, run evaluation.RunSnapshot) {
	if reason := run.UnavailableReason(); reason != "" {
		body := map[string]any{"code": "EVALUATION_UNAVAILABLE", "message": reason, "run_id": run.RunID, "status": run.Status}
		if wait := run.ActiveWait(); wait != "" {
			body["wait_reason"] = wait
		} else if run.Status == "failed" || run.Status == "blocked" {
			body["failure"] = run.ExecutionFailure()
		}
		writeJSON(w, http.StatusConflict, body)
		return
	}
	verdict, err := run.JudgeTitle()
	if err != nil {
		log.Printf("judge title: %v", err)
		writeError(w, http.StatusConflict, "EVALUATION_UNAVAILABLE", "当前运行暂不能评测")
		return
	}
	writeJSON(w, http.StatusOK, verdict)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"code": code, "message": message})
}
