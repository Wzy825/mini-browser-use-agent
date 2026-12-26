package browser

import (
	"context"
	"encoding/json"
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

// setupDownloads 建目录并开启 Chrome 下载行为。
func (s *Session) setupDownloads(ctx context.Context) error {
	dir, err := filepath.Abs(s.SessionArtifactsDir())
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	s.cdp.On("Browser.downloadWillBegin", func(_ string, data json.RawMessage) {
		var event struct{ GUID string }
		if json.Unmarshal(data, &event) == nil && event.GUID != "" {
			s.mu.Lock()
			if s.downloads != nil {
				s.downloads[event.GUID] = false
			}
			s.mu.Unlock()
		}
	})
	s.cdp.On("Browser.downloadProgress", func(_ string, data json.RawMessage) {
		var event struct{ GUID, State string }
		if json.Unmarshal(data, &event) == nil && (event.State == "completed" || event.State == "canceled") {
			s.mu.Lock()
			if event.State == "canceled" {
				delete(s.downloads, event.GUID)
			} else if _, ok := s.downloads[event.GUID]; ok {
				s.downloads[event.GUID] = true
			}
			s.mu.Unlock()
		}
	})
	return s.setDownloadDir(ctx, dir)
}

func (s *Session) setDownloadDir(ctx context.Context, dir string) error {
	if err := s.cdp.Call(ctx, "", "Browser.setDownloadBehavior", map[string]any{
		"behavior": "allow", "eventsEnabled": true,
		"downloadPath": dir,
	}, nil); err == nil {
		return nil
	}
	return s.cdp.Call(ctx, s.pageSID, "Page.setDownloadBehavior", map[string]any{
		"behavior":     "allow",
		"downloadPath": dir,
	}, nil)
}

// 每个动作使用独立目录。超时后落盘的文件不能被下一步或另一次运行认领。
func (s *Session) beginDownloads(ctx context.Context) (string, error) {
	root, err := filepath.Abs(s.SessionArtifactsDir())
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, ".step-")
	if err != nil {
		return "", err
	}
	if err := s.setDownloadDir(ctx, dir); err != nil {
		os.Remove(dir)
		return "", err
	}
	s.mu.Lock()
	s.downloads = make(map[string]bool)
	s.mu.Unlock()
	return dir, nil
}

func scanNewFiles(dir string) (complete []string, partial bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasSuffix(name, ".crdownload") || strings.HasSuffix(name, ".tmp") {
			partial = true
			continue
		}
		complete = append(complete, name)
	}
	return complete, partial
}

// collectDownloads 动作后把新下载文件改成带步号的名字，生成 ArtifactRef。
func (s *Session) collectDownloads(ctx context.Context, runID string, step int, dir string) []ArtifactRef {
	// 下载事件能早于目录项出现。老版 Page 接口没有事件，仍检查临时文件。
	start := time.Now()
	var found []string
	for {
		s.mu.RLock()
		count := len(s.downloads)
		pending := false
		for _, done := range s.downloads {
			if !done {
				pending = true
				break
			}
		}
		s.mu.RUnlock()
		var partial bool
		found, partial = scanNewFiles(dir)
		if !pending && !partial && len(found) >= count && (len(found) > 0 || time.Since(start) >= 300*time.Millisecond) {
			break
		}
		if time.Since(start) >= 5*time.Second {
			break
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(50 * time.Millisecond):
		}
	}
	if len(found) == 0 {
		return nil
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var refs []ArtifactRef
	for _, name := range found {
		safe := filepath.Base(name)
		if safe == "" || safe == "." || safe == ".." || strings.ContainsAny(safe, `/\`) {
			continue
		}
		uniq := strconv.FormatInt(time.Now().UnixNano(), 36)
		newName := "dl_" + safeRunID(runID) + "_step" + strconv.Itoa(step) + "_" + uniq + "_" + safe
		oldPath := filepath.Join(dir, safe)
		newPath := filepath.Join(s.SessionArtifactsDir(), newName)
		if _, err := os.Stat(newPath); err == nil {
			continue // 不覆盖已存在产物
		}
		if err := os.Rename(oldPath, newPath); err != nil {
			continue
		}
		info, err := os.Stat(newPath)
		if err != nil {
			continue
		}
		ref := s.artifactRef(runID, "downloads", newName)
		if ref == "" {
			continue
		}
		refs = append(refs, ArtifactRef{
			Ref: ref, Type: "download", Size: info.Size(), Ts: now, StepNo: step,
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
