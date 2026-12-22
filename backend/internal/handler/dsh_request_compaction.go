package handler

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const (
	dshRequestCompactionHeader          = "x-deepseek-harness-compact"
	dshRequestCompactionUserAgentPrefix = "deepseek-harness/"
	dshRequestCompactionErrorCode       = "context_window_exceeded"
	dshRequestCompactionOverflowMessage = "context window exceeded: request body is too large; compact the conversation and retry"
)

func dshRequestCompactionRequired(userAgent, platform, compactHeader string, bodyBytes, thresholdMB int) bool {
	if thresholdMB <= 0 || bodyBytes <= 0 || platform != service.PlatformDeepseek {
		return false
	}
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(userAgent)), dshRequestCompactionUserAgentPrefix) {
		return false
	}
	if strings.TrimSpace(compactHeader) == "1" {
		return false
	}
	return int64(bodyBytes) > int64(thresholdMB)<<20
}

// 2026-12-22 coder(lq): 这里只处理 Chat Completions；Messages 在选中原生上游后判断。
func (h *OpenAIGatewayHandler) maybeRejectDSHLargeRequest(c *gin.Context, reqLog *zap.Logger, apiKey *service.APIKey, bodyBytes int) bool {
	if h == nil || h.gatewayService == nil || c == nil || c.Request == nil || bodyBytes <= 0 {
		return false
	}
	userAgent := c.GetHeader("User-Agent")
	compactHeader := c.GetHeader(dshRequestCompactionHeader)
	platform := openAICompatibleRequestPlatform(c.Request.Context(), apiKey)
	if platform != service.PlatformDeepseek ||
		!strings.HasPrefix(strings.ToLower(strings.TrimSpace(userAgent)), dshRequestCompactionUserAgentPrefix) ||
		strings.TrimSpace(compactHeader) == "1" {
		return false
	}
	// 2026-12-22 coder(lq): Chat Completions 没有可靠的摘要标识，仅在管理员明确选择原生溢出时沿用旧行为。
	policy := h.gatewayService.DSHPolicy(c.Request.Context(), apiKey)
	if policy.Mode != "overflow" {
		return false
	}
	thresholdMB := policy.ThresholdMB
	if !dshRequestCompactionRequired(userAgent, platform, compactHeader, bodyBytes, thresholdMB) {
		return false
	}
	if reqLog != nil {
		reqLog.Warn("dsh.request_compaction_triggered",
			zap.Int("request_body_bytes", bodyBytes),
			zap.Int("threshold_mb", thresholdMB),
		)
	}
	writeDSHRequestCompactionError(c, false)
	return true
}

func writeDSHRequestCompactionError(c *gin.Context, anthropicEnvelope bool) {
	errorPayload := gin.H{
		"type":    "invalid_request_error",
		"code":    dshRequestCompactionErrorCode,
		"message": dshRequestCompactionOverflowMessage,
	}
	envelope := gin.H{"error": errorPayload}
	if anthropicEnvelope {
		envelope = gin.H{"type": "error", "error": errorPayload}
	}
	c.JSON(http.StatusBadRequest, envelope)
}
