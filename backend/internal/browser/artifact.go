package browser

import (
	"context"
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
	dir := s.SessionArtifactsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := s.cdp.Call(ctx, "", "Browser.setDownloadBehavior", map[string]any{
		"behavior":     "allow",
		"downloadPath": dir,
	}, nil); err == nil {
		return nil
	}
	return s.cdp.Call(ctx, s.pageSID, "Page.setDownloadBehavior", map[string]any{
		"behavior":     "allow",
		"downloadPath": dir,
	}, nil)
}

func (s *Session) snapshotDownloads() map[string]int64 {
	out := map[string]int64{}
	entries, err := os.ReadDir(s.SessionArtifactsDir())
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if info, err := e.Info(); err == nil {
			out[e.Name()] = info.Size()
		}
	}
	return out
}

func scanNewFiles(dir string, before map[string]int64) (complete []string, partial bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, false
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if _, ok := before[name]; ok {
			continue
		}
		if strings.HasSuffix(name, ".crdownload") || strings.HasSuffix(name, ".tmp") {
			partial = true
			continue
		}
		complete = append(complete, name)
	}
	return complete, partial
}

// collectDownloads 动作后把新下载文件改成带步号的名字，生成 ArtifactRef。
func (s *Session) collectDownloads(runID string, step int, before map[string]int64) []ArtifactRef {
	dir := s.SessionArtifactsDir()

	found, partial := scanNewFiles(dir, before)
	for i := 0; i < 6 && !partial && len(found) == 0; i++ {
		time.Sleep(50 * time.Millisecond)
		found, partial = scanNewFiles(dir, before)
	}
	if !partial && len(found) == 0 {
		return nil
	}
	deadline := time.Now().Add(5 * time.Second)
	for partial || len(found) == 0 {
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(150 * time.Millisecond)
		found, partial = scanNewFiles(dir, before)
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
		newPath := filepath.Join(dir, newName)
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
