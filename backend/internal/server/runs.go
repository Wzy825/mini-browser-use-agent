package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"

	"minibrowser/backend/internal/evaluation"
)

type runSource interface {
	Snapshot(runID string) (evaluation.RunSnapshot, bool)
}

func withRun(source runSource, handle func(http.ResponseWriter, *http.Request, evaluation.RunSnapshot)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		run, ok := source.Snapshot(r.PathValue("runId"))
		if !ok {
			writeError(w, http.StatusNotFound, "RUN_NOT_FOUND", "运行不存在")
			return
		}
		handle(w, r, run)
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
	verdict, err := evaluation.JudgeTitle(run.TitleCase, run.Steps)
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

func writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		log.Printf("encode JSON: %v", err)
		status = http.StatusInternalServerError
		body = []byte(`{"code":"ENCODING_FAILED","message":"响应编码失败"}`)
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if _, err := w.Write(body); err != nil {
		log.Printf("write JSON: %v", err)
	}
}
