package browser

const (
	RecordingRecording = "recording" // 录制中（必须可查，否则别人以为没录）
	RecordingCompleted = "completed"
	RecordingFailed    = "failed"
	RecordingDiscarded = "discarded" // 会话被强杀、来不及收尾

	RecordingProducerBrowser    = "browser"    // 浏览器侧 CDP 帧序列 + 服务端合成
	RecordingProducerEvaluation = "evaluation" // 评测侧抓轨道
)

type RecordingRef struct {
	RecordingID string `json:"recording_id"`
	SessionID   string `json:"session_id"`
	RunID       string `json:"run_id,omitempty"` // 同一会话可有多次 run，录像按 run 归
	TabID       string `json:"tab_id,omitempty"` // 录的是哪个 tab；空 = 录制当时的 active
	Status      string `json:"status"`           // recording|completed|failed|discarded
	Format      string `json:"format"`           // webm（本期占位值）
	StartedAt   string `json:"started_at"`       // 回放按步定位的基准，这个字段不能省
	EndedAt     string `json:"ended_at,omitempty"`
	DurationMS  int64  `json:"duration_ms,omitempty"`
	Ref         string `json:"ref,omitempty"` // 可 GET；会话销毁后仍可访问，不是裸文件名
	Size        int64  `json:"size,omitempty"`
	Producer    string `json:"producer"` // browser|evaluation
}
type RecordingResp struct {
	SessionID string        `json:"session_id"`
	Recording *RecordingRef `json:"recording"` // 本期恒为 null
	Note      string        `json:"note,omitempty"`
}

func RecordingUnavailable(sessionID string) RecordingResp {
	return RecordingResp{
		SessionID: sessionID,
		Recording: nil,
		Note:      "本期不做录像合成（缺口清单第 7 项）;字段已定,W3 接 producer=" + RecordingProducerBrowser,
	}
}
