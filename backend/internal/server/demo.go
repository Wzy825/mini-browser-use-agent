package server

import (
	"net/http"
	"time"

	"minibrowser/backend/internal/evaluation"
)

// NewDemoRouter 提供同一会话的两次模拟运行。文件和录像仅有示例元数据。
func NewDemoRouter() *http.ServeMux {
	start := time.Date(2026, 12, 15, 2, 0, 0, 0, time.UTC)
	retry := start.Add(time.Minute)
	const session = "session_001"
	return newRouter(runQueries{
		runs: []evaluation.TitleCase{
			{RunID: "run_ok", Status: "succeeded", Expected: "销售概览", Actual: "销售概览"},
			{RunID: "run_failed", Status: "failed", Expected: "销售概览"},
		},
		events: []evaluation.StepEvent{
			{RunID: "run_ok", SessionID: session, StepNo: 1, OccurredAt: start, Action: "open",
				Change: "navigated", Status: "succeeded", Observation: "已打开测试页"},
			{RunID: "run_ok", SessionID: session, StepNo: 2, OccurredAt: start.Add(3 * time.Second),
				Action: "click", ElementID: "204", Target: "查看详情", Change: "navigated",
				Status: "succeeded", Observation: "标题变为销售概览"},
			{RunID: "run_failed", SessionID: session, StepNo: 1, OccurredAt: retry, Action: "open",
				Change: "navigated", Status: "succeeded", Observation: "已打开测试页"},
			{RunID: "run_failed", SessionID: session, StepNo: 2, OccurredAt: retry.Add(12250 * time.Millisecond),
				Action: "click", ElementID: "204", Target: "查看详情", Change: "none", Status: "failed",
				Error: &evaluation.StepError{Code: "ACTION_TIMEOUT", Message: "点击超时", Retryable: true}},
		},
		artifacts: []evaluation.Artifact{
			{ID: "artifact_1", ArtifactInput: evaluation.ArtifactInput{
				RunID: "run_ok", SessionID: session, Kind: evaluation.ArtifactDownload, StepNo: 2}},
			{ID: "artifact_2", ArtifactInput: evaluation.ArtifactInput{
				RunID: "run_failed", SessionID: session, Kind: evaluation.ArtifactScreenshot, StepNo: 2}},
		},
		recordings: map[string]evaluation.Recording{
			"run_ok":     {Ref: "demo_ok.mp4", StartedAt: start},
			"run_failed": {Ref: "demo_failed.mp4", StartedAt: retry},
		},
	})
}
