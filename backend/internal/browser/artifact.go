package browser

import (
	"context"
	"encoding/json"
	"log"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func safeRunID(runID string) string {
	var b strings.Builder
	for _, r := range runID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "run"
	}
	return b.String()
}

// ArtifactsRoot 持久产物根目录（env MBA_ARTIFACTS_DIR，默认 ./data/artifacts）。
func ArtifactsRoot() string {
	if v := strings.TrimSpace(os.Getenv("MBA_ARTIFACTS_DIR")); v != "" {
		return v
	}
	return filepath.Join(".", "data", "artifacts")
}

// SessionArtifactsDir 该会话的产物目录：<root>/<sessionID>
func (s *Session) SessionArtifactsDir() string {
	return filepath.Join(ArtifactsRoot(), s.ID)
}

// artifactRef 生成站内可取回的 source_ref（满足 runs.validAssetRef）。
func (s *Session) artifactRef(runID, kind, name string) string {
	if runID == "" {
		return ""
	}
	return "/api/runs/" + url.PathEscape(runID) + "/artifacts/" + kind + "/" + s.ID + "/" + url.PathEscape(name)
}

// Chrome 在收到响应头后才通知下载开始。此时会话可能已在执行下一步，
// 只能按目标 URL 关联动作，再按 GUID 取文件，不能把目录中所有文件归给当前运行。
type downloadTracker struct {
	dir           string
	target        string
	files         map[string]downloadFile
	pending       map[string]int // 按目标记录尚未收到开始事件的操作数
	overlap       bool           // 动作开始时已有相同目标在等待，整个动作都不能认领
	unknownSource bool           // 无 href 的操作留下了无法辨别来源的可能性
}

type downloadFile struct {
	name string
	done bool
}

func (s *Session) setupDownloads(ctx context.Context, mainFrameID string) error {
	root, err := filepath.Abs(s.SessionArtifactsDir())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, ".incoming-")
	if err != nil {
		return err
	}
	s.downloads = downloadTracker{dir: dir}
	s.cdp.On("Browser.downloadWillBegin", func(_ string, data json.RawMessage) {
		var event struct{ FrameID, GUID, URL, SuggestedFilename string }
		if json.Unmarshal(data, &event) != nil || mainFrameID == "" || event.FrameID != mainFrameID {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.downloads.started(event.URL, event.GUID, event.SuggestedFilename, s.sharedRuns)
	})
	s.cdp.On("Browser.downloadProgress", func(_ string, data json.RawMessage) {
		var event struct{ GUID, State string }
		if json.Unmarshal(data, &event) != nil {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		files := s.downloads.files
		if f, ok := files[event.GUID]; ok {
			switch event.State {
			case "completed":
				f.done = true
				files[event.GUID] = f
			case "canceled":
				delete(files, event.GUID)
			}
		}
	})
	if err := s.cdp.Call(ctx, "", "Browser.setDownloadBehavior", map[string]any{
		"behavior": "allowAndName", "eventsEnabled": true, "downloadPath": dir,
	}, nil); err != nil {
		// 旧版 Page 接口没有可靠的 GUID 文件关联。保留浏览器操作，禁止匿名落盘。
		log.Printf("session %s: download tracking unavailable: %v", s.ID, err)
		return s.cdp.Call(ctx, s.pageSID, "Page.setDownloadBehavior", map[string]any{"behavior": "deny"}, nil)
	}
	return nil
}

// Chrome 退出后再清理本会话创建的私有暂存目录。已归档文件均在其上级目录。
func (s *Session) cleanupDownloads() {
	if s.downloads.dir == "" {
		return
	}
	s.inputMu.Lock()
	defer s.inputMu.Unlock()
	if err := os.RemoveAll(s.downloads.dir); err != nil {
		log.Printf("session %s: clean up staged downloads: %v", s.ID, err)
	}
}

func (s *Session) beginDownloads(target string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := &s.downloads
	d.target, _, _ = strings.Cut(target, "#")
	d.files = make(map[string]downloadFile)
	d.overlap = d.pending[d.target] > 0
	if d.target != "" {
		if d.pending == nil {
			d.pending = make(map[string]int)
		}
		d.pending[d.target]++
	}
}

func (s *Session) endDownloads(navigated bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := &s.downloads
	if navigated {
		d.resolve(d.target)
	} else if d.files != nil && d.target == "" && len(d.files) == 0 {
		d.unknownSource = true
	}
	d.target, d.files = "", nil
}

func (d *downloadTracker) resolve(source string) {
	if d.pending[source] > 1 {
		d.pending[source]--
	} else {
		delete(d.pending, source)
	}
}

func (d *downloadTracker) started(rawURL, guid, name string, shared bool) {
	source, _, _ := strings.Cut(rawURL, "#")
	if source == "" || !localDownloadName(guid) || !localDownloadName(name) {
		return
	}
	expected := d.pending[source] > 0
	d.resolve(source)
	if d.files == nil || d.overlap {
		return
	}
	if shared && (d.unknownSource || d.target == "") {
		return
	}
	// 无链接的脚本下载仅在单一运行中接收，且不能来自旧的未决链接。
	if d.target == "" && expected {
		return
	}
	if d.target != "" && (source != d.target || !expected) {
		return
	}
	d.files[guid] = downloadFile{name: name}
}

func localDownloadName(name string) bool {
	return filepath.IsLocal(name) && name != "." && !strings.ContainsAny(name, "/\\:")
}

func (s *Session) collectDownloads(ctx context.Context, runID string, step int) []ArtifactRef {
	if runID == "" {
		return nil
	}
	start := time.Now()
	var completed map[string]downloadFile
	for {
		s.mu.RLock()
		files := s.downloads.files
		wait := len(files) == 0 && time.Since(start) < 300*time.Millisecond
		for _, f := range files {
			wait = wait || !f.done
		}
		// 旧请求若重定向至相同地址，单凭新 URL 无法判定归属。
		uncertain := s.sharedRuns && len(files) > 0 && len(s.downloads.pending) > 0
		if files == nil || (!wait && !uncertain) || time.Since(start) >= 5*time.Second {
			if !uncertain {
				completed = maps.Clone(files)
			}
			s.mu.RUnlock()
			break
		}
		s.mu.RUnlock()
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(50 * time.Millisecond):
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var refs []ArtifactRef
	for guid, file := range completed {
		if !file.done {
			continue
		}
		newName := "dl_" + safeRunID(runID) + "_step" + strconv.Itoa(step) + "_" + guid + "_" + file.name
		oldPath := filepath.Join(s.downloads.dir, guid)
		newPath := filepath.Join(s.SessionArtifactsDir(), newName)
		if _, err := os.Stat(newPath); !os.IsNotExist(err) {
			continue
		}
		if err := os.Rename(oldPath, newPath); err != nil {
			log.Printf("session %s: archive download %s failed", s.ID, guid)
			continue
		}
		info, err := os.Stat(newPath)
		if err != nil {
			continue
		}
		refs = append(refs, ArtifactRef{
			Ref: s.artifactRef(runID, "downloads", newName), Type: "download", Size: info.Size(), Ts: now, StepNo: step,
		})
	}
	return refs
}

// addStepScreenshot 成功动作后截一张图写到产物目录。
func (s *Session) addStepScreenshot(ctx context.Context, runID string, step int, out *ActResp) {
	if runID == "" {
		return
	}
	jpg, err := s.CaptureScreenshot(ctx)
	if err != nil || len(jpg) == 0 {
		return
	}
	dir := s.SessionArtifactsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	name := "shot_" + safeRunID(runID) + "_step" + strconv.Itoa(step) +
		"_" + strconv.FormatInt(time.Now().UnixNano(), 36) + ".jpg"
	if err := os.WriteFile(filepath.Join(dir, name), jpg, 0o644); err != nil {
		return
	}
	out.Artifacts = append(out.Artifacts, ArtifactRef{
		Ref:    s.artifactRef(runID, "files", name),
		Type:   "screenshot",
		Size:   int64(len(jpg)),
		Ts:     time.Now().UTC().Format(time.RFC3339),
		StepNo: step,
	})
}
