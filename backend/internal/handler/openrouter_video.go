package handler

import (
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// OpenRouterVideoGeneration handles OpenRouter's asynchronous video submission
// through /v1/videos (or /v1/videos/generations). The upstream protocol is
// OpenRouter's /api/v1/videos, not xAI's /videos/generations.
func (h *OpenAIGatewayHandler) OpenRouterVideoGeneration(c *gin.Context) {
	h.handleGrokMedia(c, service.OpenRouterVideoEndpointCreate, "")
}

// OpenRouterVideoStatus polls an OpenRouter video job.
func (h *OpenAIGatewayHandler) OpenRouterVideoStatus(c *gin.Context) {
	h.handleGrokMedia(c, service.OpenRouterVideoEndpointStatus, c.Param("request_id"))
}

// OpenRouterVideoContent streams OpenRouter video bytes.
func (h *OpenAIGatewayHandler) OpenRouterVideoContent(c *gin.Context) {
	h.handleGrokMedia(c, service.OpenRouterVideoEndpointContent, c.Param("request_id"))
}

// OpenRouterVideoModels lists OpenRouter video models. It is intentionally
// separate from the text /v1/models catalog (OpenRouter exposes /videos/models).
func (h *OpenAIGatewayHandler) OpenRouterVideoModels(c *gin.Context) {
	h.handleGrokMedia(c, service.OpenRouterVideoEndpointModels, "")
}
