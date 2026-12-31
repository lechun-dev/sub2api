package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	middleware2 "github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type museVideoModelResponse struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	Description           string   `json:"description"`
	SupportedResolutions  []string `json:"supported_resolutions"`
	SupportedDurations    []int    `json:"supported_durations"`
	SupportedAspectRatios []string `json:"supported_aspect_ratios"`
}

type museVideoCreateRequest struct {
	Model       string `json:"model"`
	Prompt      string `json:"prompt"`
	Resolution  string `json:"resolution"`
	Duration    int    `json:"duration"`
	AspectRatio string `json:"aspect_ratio"`
	APIKeyID    int64  `json:"api_key_id"`
}

var museVideoAspectRatios = []string{"16:9", "9:16", "4:3", "3:4", "1:1", "21:9"}

func museVideoSupportedDurations() []int {
	out := make([]int, 0, 27)
	for seconds := 4; seconds <= 30; seconds++ {
		out = append(out, seconds)
	}
	return out
}

func parseMuseVideoProvider(value string) (string, bool) {
	switch value {
	case service.VideoGenerationProviderMetaAPI, service.VideoGenerationProviderMuseSubscription:
		return value, true
	default:
		return "", false
	}
}

func normalizeMuseVideoStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "queued", "pending":
		return "pending"
	case "processing", "in_progress", "in-progress", "running", "generating":
		return "in_progress"
	case "completed", "complete", "succeeded", "success", "done":
		return "completed"
	case "failed", "error":
		return "failed"
	case "cancelled", "canceled":
		return "cancelled"
	default:
		return strings.ToLower(strings.TrimSpace(status))
	}
}

func museVideoDefaultModel(provider string) string {
	return "muse-video-2.0"
}

func (h *OpenAIGatewayHandler) MuseVideoModels(c *gin.Context) {
	provider, ok := parseMuseVideoProvider(c.Query("provider"))
	if !ok {
		response.Error(c, http.StatusBadRequest, "Unsupported Muse video provider")
		return
	}
	name := "Muse Video 2 — Meta 官方 API"
	description := "Meta Model API 直连，按量计费（$0.08/秒）。"
	if provider == service.VideoGenerationProviderMuseSubscription {
		name = "Muse Video 2 — muse.ai 订阅"
		description = "muse.ai 网页订阅，通过新加坡 muse2api sidecar 调用；从订阅额度扣减。"
	}
	response.Success(c, []museVideoModelResponse{{
		ID:                    museVideoDefaultModel(provider),
		Name:                  name,
		Description:           description,
		SupportedResolutions:  []string{"720p"},
		SupportedDurations:    museVideoSupportedDurations(),
		SupportedAspectRatios: museVideoAspectRatios,
	}})
}

func (h *OpenAIGatewayHandler) MuseVideoCreate(c *gin.Context) {
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "User not authenticated")
		return
	}
	provider, ok := parseMuseVideoProvider(c.Query("provider"))
	if !ok {
		response.Error(c, http.StatusBadRequest, "Unsupported Muse video provider")
		return
	}
	if h.openRouterVideoHistory == nil || h.cfg == nil {
		response.Error(c, http.StatusServiceUnavailable, "Muse video mode is unavailable")
		return
	}
	var req museVideoCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid request body")
		return
	}
	req.Prompt = strings.TrimSpace(req.Prompt)
	if req.Prompt == "" {
		response.Error(c, http.StatusBadRequest, "Prompt is required")
		return
	}
	if req.Model == "" {
		req.Model = museVideoDefaultModel(provider)
	}
	if req.Resolution == "" {
		req.Resolution = "720p"
	}
	if req.Duration == 0 {
		req.Duration = 10
	}
	if req.Duration < 4 || req.Duration > 30 {
		response.Error(c, http.StatusBadRequest, "Duration must be between 4 and 30 seconds")
		return
	}
	if req.AspectRatio == "" {
		req.AspectRatio = "16:9"
	}
	if !museVideoContainsString(museVideoAspectRatios, req.AspectRatio) {
		response.Error(c, http.StatusBadRequest, "Unsupported aspect ratio")
		return
	}
	if req.APIKeyID <= 0 {
		response.Error(c, http.StatusBadRequest, "api_key_id is required for Muse video")
		return
	}
	if h.apiKeyService == nil || h.gatewayService == nil {
		response.Error(c, http.StatusServiceUnavailable, "Muse video account service is unavailable")
		return
	}
	apiKey, err := h.apiKeyService.GetByID(c.Request.Context(), req.APIKeyID)
	if err != nil || apiKey == nil || apiKey.UserID != subject.UserID || !apiKey.IsActive() {
		response.Error(c, http.StatusForbidden, "API key is not available for this user")
		return
	}
	if apiKey.GroupID == nil {
		response.Error(c, http.StatusBadRequest, "API key has no group")
		return
	}
	account, err := h.gatewayService.SelectMuseVideoAccount(c.Request.Context(), apiKey.GroupID, provider)
	if err != nil {
		response.Error(c, http.StatusServiceUnavailable, err.Error())
		return
	}

	payload := map[string]any{
		"model": req.Model, "prompt": req.Prompt, "duration": req.Duration,
	}
	if provider == service.VideoGenerationProviderMetaAPI {
		payload["ratio"] = req.AspectRatio
		payload["resolution"] = req.Resolution
		payload["safety_identifier"] = "sub2api-user-" + strconv.FormatInt(subject.UserID, 10)
	} else {
		payload["aspect_ratio"] = req.AspectRatio
		payload["resolution"] = req.Resolution
		payload["account_id"] = strings.TrimSpace(account.GetCredential("muse2api_account_id"))
	}
	body, err := json.Marshal(payload)
	if err != nil {
		response.Error(c, http.StatusInternalServerError, "Failed to encode request")
		return
	}
	resp, err := h.museVideoUpstreamRequest(c.Request.Context(), provider, http.MethodPost, "/v1/videos", body, account)
	if err != nil {
		response.Error(c, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= http.StatusBadRequest {
		response.Error(c, http.StatusBadGateway, museVideoUpstreamError(raw, resp.StatusCode))
		return
	}
	job := map[string]any{}
	if err := json.Unmarshal(raw, &job); err != nil {
		response.Error(c, http.StatusBadGateway, "Muse upstream returned invalid JSON")
		return
	}
	id := firstStringField(job, "id")
	if id == "" {
		response.Error(c, http.StatusBadGateway, "Muse upstream response is missing the task id")
		return
	}
	job["status"] = normalizeMuseVideoStatus(firstStringField(job, "status"))
	if firstStringField(job, "status") == "" {
		job["status"] = "pending"
	}
	job["provider"] = provider
	generation := &service.OpenRouterVideoGeneration{
		JobID: id, UserID: subject.UserID, Provider: provider, Model: req.Model,
		Prompt: req.Prompt, Resolution: req.Resolution, DurationSeconds: req.Duration,
		AspectRatio: req.AspectRatio, Status: firstStringField(job, "status"),
		APIKeyID: apiKey.ID, GroupID: *apiKey.GroupID, AccountID: account.ID,
	}
	if err := h.openRouterVideoHistory.Create(c.Request.Context(), generation); err != nil {
		// The upstream job was accepted; do not hide it because the local history
		// insert failed. The response still exposes the id so the caller can poll.
	}
	response.Success(c, job)
}

func (h *OpenAIGatewayHandler) MuseVideoStatus(c *gin.Context) {
	generation, ok := h.museVideoOwnedGeneration(c)
	if !ok {
		return
	}
	account, err := h.museVideoAccountForGeneration(c, generation)
	if err != nil {
		response.Error(c, http.StatusBadGateway, err.Error())
		return
	}
	resp, err := h.museVideoUpstreamRequest(c.Request.Context(), generation.Provider, http.MethodGet,
		"/v1/videos/"+url.PathEscape(generation.JobID), nil, account)
	if err != nil {
		response.Error(c, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= http.StatusBadRequest {
		response.Error(c, http.StatusBadGateway, museVideoUpstreamError(raw, resp.StatusCode))
		return
	}
	job := map[string]any{}
	if err := json.Unmarshal(raw, &job); err != nil {
		response.Error(c, http.StatusBadGateway, "Muse upstream returned invalid JSON")
		return
	}
	h.museVideoApplyJobState(c.Request.Context(), generation, job)
	if firstStringField(job, "status") == "completed" {
		h.museVideoBillCompleted(c, generation)
	}
	response.Success(c, job)
}

func (h *OpenAIGatewayHandler) MuseVideoContent(c *gin.Context) {
	generation, ok := h.museVideoOwnedGeneration(c)
	if !ok {
		return
	}
	account, err := h.museVideoAccountForGeneration(c, generation)
	if err != nil {
		response.Error(c, http.StatusBadGateway, err.Error())
		return
	}
	resp, err := h.museVideoUpstreamRequest(c.Request.Context(), generation.Provider, http.MethodGet,
		"/v1/videos/"+url.PathEscape(generation.JobID)+"/content", nil, account)
	if err != nil {
		response.Error(c, http.StatusBadGateway, err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= http.StatusBadRequest {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 128<<10))
		response.Error(c, http.StatusBadGateway, museVideoUpstreamError(raw, resp.StatusCode))
		return
	}
	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if contentType == "" {
		contentType = "video/mp4"
	}
	capture, _ := h.openRouterVideoHistory.BeginContentCapture(c.Request.Context(), generation.JobID)
	c.Header("Content-Type", contentType)
	if resp.ContentLength > 0 {
		c.Header("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	c.Header("Content-Disposition", `attachment; filename="muse-video.mp4"`)
	c.Status(http.StatusOK)
	var dst io.Writer = c.Writer
	if capture != nil {
		dst = io.MultiWriter(c.Writer, capture)
	}
	_, copyErr := io.Copy(dst, resp.Body)
	if capture != nil {
		if copyErr != nil {
			capture.Abort()
		} else if err := capture.Commit(c.Request.Context(), contentType); err != nil {
			// The video was delivered successfully; storage failure is logged by the
			// capture path and must not turn the completed download into an error.
		}
	}
	cost := museVideoUsageCost(generation.DurationSeconds)
	_ = h.openRouterVideoHistory.RecordStatus(c.Request.Context(), generation.JobID, "completed", &cost, "")
	h.museVideoBillCompleted(c, generation)
}

func (h *OpenAIGatewayHandler) museVideoOwnedGeneration(c *gin.Context) (*service.OpenRouterVideoGeneration, bool) {
	if h.openRouterVideoHistory == nil {
		response.Error(c, http.StatusServiceUnavailable, "Muse video history is unavailable")
		return nil, false
	}
	subject, ok := middleware2.GetAuthSubjectFromContext(c)
	if !ok {
		response.Error(c, http.StatusUnauthorized, "User not authenticated")
		return nil, false
	}
	generation, err := h.openRouterVideoHistory.GetByJobID(c.Request.Context(), c.Param("id"))
	if err != nil || generation == nil {
		response.Error(c, http.StatusNotFound, "Video generation not found")
		return nil, false
	}
	role, _ := middleware2.GetUserRoleFromContext(c)
	if generation.UserID != subject.UserID && role != "admin" {
		response.Error(c, http.StatusNotFound, "Video generation not found")
		return nil, false
	}
	if generation.Provider != service.VideoGenerationProviderMetaAPI &&
		generation.Provider != service.VideoGenerationProviderMuseSubscription {
		response.Error(c, http.StatusNotFound, "Video generation not found")
		return nil, false
	}
	return generation, true
}

func (h *OpenAIGatewayHandler) museVideoAccountForGeneration(c *gin.Context, generation *service.OpenRouterVideoGeneration) (*service.Account, error) {
	if generation == nil || generation.AccountID <= 0 {
		return nil, fmt.Errorf("Muse video account is missing from history")
	}
	if h.gatewayService == nil {
		return nil, fmt.Errorf("Muse video account service is unavailable")
	}
	return h.gatewayService.GetAccountByIDForMuse(c.Request.Context(), generation.AccountID)
}

func (h *OpenAIGatewayHandler) museVideoApplyJobState(ctx context.Context, generation *service.OpenRouterVideoGeneration, job map[string]any) {
	status := normalizeMuseVideoStatus(firstStringField(job, "status"))
	if status == "" {
		status = generation.Status
	}
	job["status"] = status
	job["provider"] = generation.Provider
	var cost *float64
	if status == "completed" {
		value := museVideoUsageCost(generation.DurationSeconds)
		cost = &value
		job["usage"] = map[string]any{"cost": value}
	}
	errorMessage := museVideoJobError(job)
	_ = h.openRouterVideoHistory.RecordStatus(ctx, generation.JobID, status, cost, errorMessage)
}

func museVideoUsageCost(durationSeconds int) float64 {
	return float64(durationSeconds) * 0.08
}

// museVideoBillCompleted uses the existing gateway usage recorder (the same
// video-cost path as OpenRouter) once per completed task. The billing claim is
// the idempotency barrier for repeated status/content polling.
func (h *OpenAIGatewayHandler) museVideoBillCompleted(c *gin.Context, generation *service.OpenRouterVideoGeneration) {
	if h == nil || h.gatewayService == nil || h.apiKeyService == nil || generation == nil || generation.APIKeyID <= 0 {
		return
	}
	ctx := c.Request.Context()
	apiKey, err := h.apiKeyService.GetByID(ctx, generation.APIKeyID)
	if err != nil || apiKey == nil || apiKey.UserID != generation.UserID {
		return
	}
	account, err := h.gatewayService.GetAccountByIDForMuse(ctx, generation.AccountID)
	if err != nil || account == nil {
		return
	}
	claimed, err := h.gatewayService.ClaimGrokVideoBilling(ctx, generation.JobID, generation.UserID, apiKey.ID)
	if err != nil || !claimed {
		return
	}
	cost := museVideoUsageCost(generation.DurationSeconds)
	result := &service.OpenAIForwardResult{
		RequestID:            generation.JobID,
		ResponseID:           generation.JobID,
		Model:                generation.Model,
		BillingModel:         generation.Model,
		UpstreamModel:        generation.Model,
		VideoCount:           1,
		VideoStatus:          "completed",
		VideoResolution:      generation.Resolution,
		VideoDurationSeconds: generation.DurationSeconds,
		VideoUpstreamCostUSD: &cost,
	}
	recordGrokMediaUsage(c, h, logger.L(), apiKey,
		middleware2.AuthSubject{UserID: generation.UserID}, nil, account,
		result, generation.Model, nil, generation.JobID)
}

func (h *OpenAIGatewayHandler) museVideoUpstreamRequest(ctx context.Context, provider, method, path string, body []byte, account *service.Account) (*http.Response, error) {
	cfg := h.cfg.MuseVideo
	base := ""
	apiKey := ""
	if provider == service.VideoGenerationProviderMetaAPI {
		base = strings.TrimRight(strings.TrimSpace(cfg.MetaBaseURL), "/")
		if account == nil {
			return nil, fmt.Errorf("Muse Meta API account is missing")
		}
		apiKey = strings.TrimSpace(account.GetCredential("api_key"))
	} else {
		base = strings.TrimRight(strings.TrimSpace(cfg.SubscriptionBaseURL), "/")
		apiKey = strings.TrimSpace(cfg.SubscriptionAPIKey)
	}
	if base == "" || apiKey == "" {
		return nil, fmt.Errorf("provider not configured: %s", provider)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if provider == service.VideoGenerationProviderMetaAPI && strings.TrimSpace(cfg.MetaProxyURL) != "" {
		proxyURL, err := url.Parse(strings.TrimSpace(cfg.MetaProxyURL))
		if err != nil {
			return nil, err
		}
		transport.Proxy = http.ProxyURL(proxyURL)
	}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Minute}
	return client.Do(req)
}

func firstStringField(value map[string]any, keys ...string) string {
	for _, key := range keys {
		if raw, ok := value[key]; ok {
			if text, ok := raw.(string); ok {
				return strings.TrimSpace(text)
			}
		}
	}
	return ""
}

func museVideoJobError(job map[string]any) string {
	value, ok := job["error"]
	if !ok || value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}

func museVideoUpstreamError(raw []byte, status int) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed != "" {
		if len(trimmed) > 1000 {
			trimmed = trimmed[:1000]
		}
		return fmt.Sprintf("Muse upstream HTTP %d: %s", status, trimmed)
	}
	return fmt.Sprintf("Muse upstream HTTP %d", status)
}

func museVideoContainsString(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}
