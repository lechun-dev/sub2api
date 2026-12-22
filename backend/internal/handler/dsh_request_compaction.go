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

// dshRequestCompactionRequired checks the non-database parts of the gate. The
// caller only reads the threshold setting after these cheap checks pass.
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

// maybeRejectDSHLargeRequest returns an Anthropic/OpenAI context-overflow
// error before any upstream forwarding. DSH's existing overflow recovery then
// compacts its conversation and retries the request.
func (h *OpenAIGatewayHandler) maybeRejectDSHLargeRequest(c *gin.Context, reqLog *zap.Logger, platform string, bodyBytes int, anthropicEnvelope bool) bool {
	if h == nil || h.gatewayService == nil || c == nil || c.Request == nil || bodyBytes <= 0 {
		return false
	}
	userAgent := c.GetHeader("User-Agent")
	compactHeader := c.GetHeader(dshRequestCompactionHeader)
	if platform != service.PlatformDeepseek ||
		!strings.HasPrefix(strings.ToLower(strings.TrimSpace(userAgent)), dshRequestCompactionUserAgentPrefix) ||
		strings.TrimSpace(compactHeader) == "1" {
		return false
	}
	thresholdMB := h.gatewayService.GetDSHRequestCompactionThresholdMB(c.Request.Context())
	if !dshRequestCompactionRequired(userAgent, platform, compactHeader, bodyBytes, thresholdMB) {
		return false
	}
	if reqLog != nil {
		reqLog.Warn("dsh.request_compaction_triggered",
			zap.Int("request_body_bytes", bodyBytes),
			zap.Int("threshold_mb", thresholdMB),
		)
	}
	writeDSHRequestCompactionError(c, anthropicEnvelope)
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
