package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"minibrowser/backend/internal/browser"

	"github.com/gin-gonic/gin"
)

// handleArtifactFile 取回浏览器产物：
// /api/runs/{runId}/artifacts/{kind}/{sid}/{name}
func (d Deps) handleArtifactFile(c *gin.Context) {
	sid := c.Param("sid")
	name := c.Param("name")
	if sid == "" || name == "" {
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
