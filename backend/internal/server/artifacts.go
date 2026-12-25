package server

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"minibrowser/backend/internal/browser"

	"github.com/gin-gonic/gin"
)

// handleArtifactFile 取回浏览器产物：
// /api/runs/{runId}/artifacts/{kind}/{sid}/{name}
func (d Deps) handleArtifactFile(c *gin.Context) {
	runID := c.Param("runId")
	sid := c.Param("sid")
	name := c.Param("name")
	if runID == "" || sid == "" || name == "" {
		writeError(c.Writer, http.StatusBadRequest, "INVALID_INPUT", "缺少参数")
		return
	}
	if strings.ContainsAny(name, `/\`) || name == "." || name == ".." || strings.HasPrefix(name, ".") {
		writeError(c.Writer, http.StatusBadRequest, "INVALID_INPUT", "非法文件名")
		return
	}
	if strings.ContainsAny(sid, `/\`) || sid == "." || sid == ".." {
		writeError(c.Writer, http.StatusBadRequest, "INVALID_INPUT", "非法会话编号")
		return
	}
	if d.History == nil {
		writeError(c.Writer, http.StatusNotFound, "ARTIFACT_NOT_FOUND", "产物不存在")
		return
	}

	// 从路径里取 kind：/api/runs/{runID}/artifacts/{kind}/{sid}/{name}
	parts := strings.Split(strings.Trim(c.Request.URL.Path, "/"), "/")
	if len(parts) != 7 || parts[0] != "api" || parts[1] != "runs" ||
		parts[3] != "artifacts" || parts[5] != sid {
		writeError(c.Writer, http.StatusNotFound, "ARTIFACT_NOT_FOUND", "产物不存在")
		return
	}
	kind := parts[4]
	if kind != "downloads" && kind != "files" && kind != "recordings" {
		writeError(c.Writer, http.StatusNotFound, "ARTIFACT_NOT_FOUND", "产物不存在")
		return
	}

	// 该 run（未删除）必须登记过这条精确 ref（含会话）
	snap, err := d.History.EvaluationSnapshot(c.Request.Context(), runID)
	if err != nil {
		writeError(c.Writer, http.StatusNotFound, "ARTIFACT_NOT_FOUND", "产物不存在")
		return
	}
	wantRef := "/api/runs/" + url.PathEscape(runID) + "/artifacts/" + kind + "/" + sid + "/" + url.PathEscape(name)
	found := snap.Recording.Ref == wantRef
	for _, a := range snap.Artifacts {
		if a.SourceRef == wantRef && a.SessionID == sid {
			found = true
			break
		}
	}
	if !found {
		writeError(c.Writer, http.StatusNotFound, "ARTIFACT_NOT_FOUND", "产物不存在")
		return
	}

	root, err := filepath.Abs(browser.ArtifactsRoot())
	if err != nil {
		writeError(c.Writer, http.StatusInternalServerError, "ARTIFACT_ERROR", "产物目录不可用")
		return
	}
	dir := filepath.Join(root, filepath.Base(sid))
	absPath, err := filepath.Abs(filepath.Join(dir, filepath.Base(name)))
	if err != nil || !strings.HasPrefix(absPath, dir+string(os.PathSeparator)) {
		writeError(c.Writer, http.StatusBadRequest, "INVALID_INPUT", "路径越界")
		return
	}
	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		writeError(c.Writer, http.StatusNotFound, "ARTIFACT_NOT_FOUND", "产物不存在")
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.FileAttachment(absPath, name)
}
