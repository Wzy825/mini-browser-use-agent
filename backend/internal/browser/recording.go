package browser

import (
	"os"
	"path/filepath"
	"strings"
)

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
		Note:      "该会话没有录像文件（会话未录到帧、或被提前关闭）",
	}
}
func validSessionIDForArtifact(id string) bool {
	if id == "" || len(id) > 64 || strings.ContainsAny(id, `/\`) {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

// SessionRecordingFile 按会话查磁盘上的录像（不依赖内存会话，停会话后仍可查）。
func SessionRecordingFile(sessionID string) (path, format string, size int64, ok bool) {
	if !validSessionIDForArtifact(sessionID) {
		return "", "", 0, false
	}
	dir := filepath.Join(ArtifactsRoot(), sessionID)
	for _, cand := range []struct{ name, format string }{
		{"recording.mp4", "mp4"}, {"recording.gif", "gif"},
	} {
		p := filepath.Join(dir, cand.name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p, cand.format, info.Size(), true
		}
	}
	return "", "", 0, false
}
