package handler

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func canAccessOpenRouterVideoGeneration(c *gin.Context, generation *service.OpenRouterVideoGeneration) bool {
	if generation == nil {
		return false
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		return false
	}
	if generation.UserID == subject.UserID {
		return true
	}
	role, ok := middleware2.GetUserRoleFromContext(c)
	return ok && role == "admin"
}

// OpenRouterVideoHistoryList returns the current user's durable OpenRouter
// video history. An administrator may pass scope=all to see every user.
func (h *OpenAIGatewayHandler) OpenRouterVideoHistoryList(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "User not authenticated")
		return
	}
	if h.openRouterVideoHistory == nil {
		response.Error(c, http.StatusServiceUnavailable, "Video history is unavailable")
		return
	}
	includeAll := false
	if c.Query("scope") == "all" {
		role, hasRole := middleware2.GetUserRoleFromContext(c)
		if !hasRole || role != "admin" {
			response.Error(c, http.StatusForbidden, "Only administrators can view all video history")
			return
		}
		includeAll = true
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	items, total, page, pageSize, err := h.openRouterVideoHistory.List(
		c.Request.Context(), subject.UserID, includeAll, page, pageSize,
	)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Failed to load video history")
		return
	}
	response.Success(c, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// OpenRouterVideoHistoryDelete deletes one history entry and its private MP4.
func (h *OpenAIGatewayHandler) OpenRouterVideoHistoryDelete(c *gin.Context) {
	if h.openRouterVideoHistory == nil {
		response.Error(c, http.StatusServiceUnavailable, "Video history is unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Error(c, http.StatusBadRequest, "Invalid video history id")
		return
	}
	generation, err := h.openRouterVideoHistory.GetByID(c.Request.Context(), id)
	if err != nil || !canAccessOpenRouterVideoGeneration(c, generation) {
		response.Error(c, http.StatusNotFound, "Video history entry not found")
		return
	}
	if _, err := h.openRouterVideoHistory.Delete(c.Request.Context(), id); err != nil {
		response.Error(c, http.StatusInternalServerError, "Failed to delete video history")
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

// OpenRouterVideoHistoryContent serves a locally persisted video after the
// caller has authenticated and passed the owner/admin check. MP4 files are
// never exposed as a public directory; the only read path is this route.
func (h *OpenAIGatewayHandler) OpenRouterVideoHistoryContent(c *gin.Context) {
	if h.openRouterVideoHistory == nil {
		response.Error(c, http.StatusServiceUnavailable, "Video history is unavailable")
		return
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		response.Error(c, http.StatusBadRequest, "Invalid video history id")
		return
	}
	_ = h.openRouterVideoHistory.CleanupExpired(c.Request.Context())
	generation, err := h.openRouterVideoHistory.GetByID(c.Request.Context(), id)
	if err != nil || !canAccessOpenRouterVideoGeneration(c, generation) {
		response.Error(c, http.StatusNotFound, "Video history entry not found")
		return
	}
	reader, err := h.openRouterVideoHistory.OpenContent(c.Request.Context(), generation)
	if err != nil {
		response.Error(c, http.StatusNotFound, "Video file has expired or was deleted")
		return
	}
	defer reader.Close()
	if ct := strings.TrimSpace(generation.ContentType); ct != "" {
		c.Header("Content-Type", ct)
	}
	if generation.FileSize > 0 {
		c.Header("Content-Length", strconv.FormatInt(generation.FileSize, 10))
	}
	c.Header("Content-Disposition", `attachment; filename="openrouter-video.mp4"`)
	c.Status(http.StatusOK)
	_, _ = io.Copy(c.Writer, reader)
}

func (h *OpenAIGatewayHandler) recordOpenRouterVideoHistoryCreated(
	ctx context.Context,
	requestInfo service.GrokMediaRequestInfo,
	result *service.OpenAIForwardResult,
	apiKey *service.APIKey,
	subject middleware2.AuthSubject,
	account *service.Account,
) error {
	if h.openRouterVideoHistory == nil || result == nil || strings.TrimSpace(result.ResponseID) == "" {
		return nil
	}
	var groupID int64
	if apiKey != nil && apiKey.GroupID != nil {
		groupID = *apiKey.GroupID
	}
	var accountID int64
	if account != nil {
		accountID = account.ID
	}
	generation := &service.OpenRouterVideoGeneration{
		JobID:           result.ResponseID,
		UserID:          subject.UserID,
		Model:           requestInfo.Model,
		Prompt:          requestInfo.Prompt,
		Resolution:      result.VideoResolution,
		DurationSeconds: result.VideoDurationSeconds,
		AspectRatio:     requestInfo.AspectRatio,
		Status:          result.VideoStatus,
		UsageCost:       result.VideoUpstreamCostUSD,
		GroupID:         groupID,
		AccountID:       accountID,
	}
	if apiKey != nil {
		generation.APIKeyID = apiKey.ID
	}
	// History is additive and must not fail the job receipt.
	return h.openRouterVideoHistory.Create(ctx, generation)
}

func (h *OpenAIGatewayHandler) recordOpenRouterVideoHistoryStatus(
	ctx context.Context,
	jobID string,
	result *service.OpenAIForwardResult,
) error {
	if h.openRouterVideoHistory == nil || result == nil || strings.TrimSpace(jobID) == "" {
		return nil
	}
	status := strings.TrimSpace(result.VideoStatus)
	if status == "" && result.VideoCount > 0 {
		status = "completed"
	}
	return h.openRouterVideoHistory.RecordStatus(
		ctx, jobID, status, result.VideoUpstreamCostUSD, result.VideoErrorMessage,
	)
}
