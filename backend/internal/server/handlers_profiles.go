package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"minibrowser/backend/internal/browser"
)

func (d Deps) handleListProfiles(c *gin.Context) {
	if d.Profiles == nil {
		notImplemented(c, "Profile 列表")
		return
	}
	c.JSON(http.StatusOK, browser.ListProfilesResp{Profiles: d.Profiles.List(projectID(c))})
}

func (d Deps) handleCreateProfile(c *gin.Context) {
	if d.Profiles == nil {
		notImplemented(c, "Profile 创建")
		return
	}
	var req browser.CreateProfileReq
	if err := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)).Decode(&req); err != nil {
		writeCode(c, browser.ErrInvalidInput, "请求体不是合法 JSON")
		return
	}
	p, err := d.Profiles.Create(projectID(c), req.Name)
	if err != nil {
		writeCodeError(c, err)
		return
	}
	c.JSON(http.StatusCreated, p)
}

func (d Deps) handleGetProfile(c *gin.Context) {
	if d.Profiles == nil {
		notImplemented(c, "Profile 详情")
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		writeCode(c, browser.ErrInvalidInput, "Profile 编号不能为空")
		return
	}
	p, err := d.Profiles.Get(projectID(c), id)
	if err != nil {
		writeCodeError(c, err)
		return
	}
	if p.DeletedAt != "" {
		writeCode(c, browser.ErrProfileNotFound, "该 Profile 已删除")
		return
	}
	c.JSON(http.StatusOK, p)
}

func (d Deps) handleRestoreProfile(c *gin.Context) {
	if d.Profiles == nil {
		notImplemented(c, "Profile 恢复")
		return
	}
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		writeCode(c, browser.ErrInvalidInput, "Profile 编号不能为空")
		return
	}
	p, err := d.Profiles.Restore(projectID(c), id, time.Now())
	if err != nil {
		writeCodeError(c, err)
		return
	}
	c.JSON(http.StatusOK, p)
}
