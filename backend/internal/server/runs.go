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

// 首轮联调只读取启动时提供的标题任务快照。
type runQueries struct {
	runs       []evaluation.TitleCase
	events     []evaluation.StepEvent
	artifacts  []evaluation.Artifact
	recordings map[string]evaluation.Recording
}

func (q *runQueries) withRun(handle func(http.ResponseWriter, *http.Request, evaluation.TitleCase)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("runId")
		for _, run := range q.runs {
			if run.RunID == id {
				handle(w, r, run)
				return
			}
		}
		writeError(w, http.StatusNotFound, "RUN_NOT_FOUND", "运行不存在")
	}
}

func (q *runQueries) timeline(w http.ResponseWriter, _ *http.Request, run evaluation.TitleCase) {
	writeJSON(w, http.StatusOK, map[string]any{
		"run_id": run.RunID,
		"steps":  evaluation.StepsForRun(q.events, run.RunID),
	})
}

func (q *runQueries) listArtifacts(w http.ResponseWriter, _ *http.Request, run evaluation.TitleCase) {
	writeJSON(w, http.StatusOK, map[string]any{
		"run_id":    run.RunID,
		"artifacts": evaluation.ArtifactsForRun(q.artifacts, run.RunID),
	})
}

func (q *runQueries) replay(w http.ResponseWriter, r *http.Request, run evaluation.TitleCase) {
	query, queryErr := url.ParseQuery(r.URL.RawQuery)
	step, err := strconv.ParseUint(query.Get("step_no"), 10, 31)
	if queryErr != nil || len(query["step_no"]) != 1 || err != nil || step == 0 {
		writeError(w, http.StatusBadRequest, "INVALID_STEP_NO", "请提供一个正整数 step_no")
		return
	}
	position, err := evaluation.LocateReplay(run.RunID, int(step), q.events, q.recordings)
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

func (q *runQueries) evaluate(w http.ResponseWriter, _ *http.Request, run evaluation.TitleCase) {
	verdict, err := evaluation.JudgeTitle(run, q.events)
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
