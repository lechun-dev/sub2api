package admin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func dshGroupError(c *gin.Context, err error) {
	if errors.Is(err, service.ErrGroupNotFound) {
		response.BadRequest(c, "请选择有效的 DeepSeek 分组")
		return
	}
	response.Error(c, http.StatusServiceUnavailable, "DSH 配置暂不可用")
}

func (h *SettingHandler) GetGroupDSH(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	ctx := c.Request.Context()
	cfg, err := h.settingService.GetDSHConfig(ctx, id)
	if err != nil {
		dshGroupError(c, err)
		return
	}
	response.Success(c, gin.H{"config": cfg, "stats": h.settingService.DSHStats(ctx, id)})
}

func (h *SettingHandler) SaveGroupDSH(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	var cfg service.DSHConfig
	if err := c.ShouldBindJSON(&cfg); err != nil {
		response.BadRequest(c, "DSH 配置格式无效")
		return
	}
	if err := cfg.Validate(); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	if err := h.settingService.SetDSHConfig(c.Request.Context(), id, cfg); err != nil {
		dshGroupError(c, err)
		return
	}
	response.Success(c, gin.H{"saved": true})
}
