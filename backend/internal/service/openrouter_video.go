package service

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

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// OpenRouter Video Generation API（https://openrouter.ai/docs/api_reference/videos）：
// POST /api/v1/videos（202 + job id/polling_url）→ GET /api/v1/videos/{jobId}
// → GET /api/v1/videos/{jobId}/content；GET /api/v1/videos/models 列出视频模型。
// 与文本协议完全独立，模型目录也是单独的 /videos/models。

const (
	OpenRouterVideoEndpointCreate  GrokMediaEndpoint = "openrouter_video_create"
	OpenRouterVideoEndpointStatus  GrokMediaEndpoint = "openrouter_video_status"
	OpenRouterVideoEndpointContent GrokMediaEndpoint = "openrouter_video_content"
	OpenRouterVideoEndpointModels  GrokMediaEndpoint = "openrouter_video_models"
)

func (e GrokMediaEndpoint) IsOpenRouterVideo() bool {
	switch e {
	case OpenRouterVideoEndpointCreate, OpenRouterVideoEndpointStatus, OpenRouterVideoEndpointContent, OpenRouterVideoEndpointModels:
		return true
	default:
		return false
	}
}

func (e GrokMediaEndpoint) IsOpenRouterVideoLookup() bool {
	return e == OpenRouterVideoEndpointStatus || e == OpenRouterVideoEndpointContent
}

// openRouterVideoBaseURL 返回 OpenRouter 文本/视频共用的 API 基址（通常为
// https://openrouter.ai/api/v1）。视频接口与 Chat/Responses 共用该 origin。
func openRouterVideoBaseURL(account *Account) (string, error) {
	if account == nil || !account.IsOpenRouter() {
		return "", fmt.Errorf("openrouter video requires an openrouter account")
	}
	base := strings.TrimSpace(account.GetOpenAIFormatBaseURL())
	if base == "" {
		return "", fmt.Errorf("openrouter video account %d has no base url", account.ID)
	}
	return base, nil
}

func openRouterVideoTargetURL(base string, endpoint GrokMediaEndpoint, requestID, index string) (string, error) {
	requestID = strings.TrimSpace(requestID)
	switch endpoint {
	case OpenRouterVideoEndpointCreate:
		return buildOpenAIEndpointURL(base, "/v1/videos"), nil
	case OpenRouterVideoEndpointModels:
		return buildOpenAIEndpointURL(base, "/v1/videos/models"), nil
	case OpenRouterVideoEndpointStatus:
		if requestID == "" {
			return "", fmt.Errorf("openrouter video request id is required")
		}
		return buildOpenAIEndpointURL(base, "/v1/videos/"+url.PathEscape(requestID)), nil
	case OpenRouterVideoEndpointContent:
		if requestID == "" {
			return "", fmt.Errorf("openrouter video request id is required")
		}
		target := buildOpenAIEndpointURL(base, "/v1/videos/"+url.PathEscape(requestID)+"/content")
		if strings.TrimSpace(index) != "" {
			target += "?index=" + url.QueryEscape(strings.TrimSpace(index))
		}
		return target, nil
	default:
		return "", fmt.Errorf("unsupported openrouter video endpoint: %s", endpoint)
	}
}

// openRouterVideoProxyBaseURL 返回可从外部访问 sub2api 的地址前缀（无 scheme/host
// 时退化为相对路径，保证测试和反代路径不丢失）。X-Forwarded-* 由前置 nginx 设置。
func openRouterVideoProxyBaseURL(c *gin.Context) string {
	prefix := "/v1"
	if c != nil && c.Request != nil && c.Request.URL != nil {
		if !strings.HasPrefix(c.Request.URL.Path, "/v1/") && c.Request.URL.Path != "/v1" {
			prefix = ""
		}
	}
	host := ""
	proto := ""
	if c != nil {
		if c.Request != nil {
			host = strings.TrimSpace(c.Request.Host)
		}
		host = firstNonEmptyString(strings.TrimSpace(c.GetHeader("X-Forwarded-Host")), host)
		proto = strings.TrimSpace(c.GetHeader("X-Forwarded-Proto"))
		if proto == "" && c.Request != nil && c.Request.TLS != nil {
			proto = "https"
		}
		if proto == "" {
			proto = "http"
		}
	}
	if host == "" {
		return prefix
	}
	return proto + "://" + host + prefix
}

func openRouterVideoProxyURL(c *gin.Context, requestID, suffix, index string) string {
	base := openRouterVideoProxyBaseURL(c)
	if base == "" {
		return ""
	}
	target := base + "/videos/" + url.PathEscape(strings.TrimSpace(requestID))
	if suffix != "" {
		target += "/" + strings.TrimLeft(suffix, "/")
	}
	if strings.TrimSpace(index) != "" {
		target += "?index=" + url.QueryEscape(strings.TrimSpace(index))
	}
	return target
}

// rewriteOpenRouterVideoResponse 将 OpenRouter 返回的 polling_url 及下载地址改写为
// sub2api 的视频代理地址：客户端只能拿到 sub2api 的地址，避免把 OpenRouter key
// 或 OpenRouter 账号的请求凭证暴露给客户端，也让 content 请求走 sub2api 的计费/归属校验。
func rewriteOpenRouterVideoResponse(body []byte, c *gin.Context, requestID string) []byte {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return body
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var value map[string]any
	if err := decoder.Decode(&value); err != nil {
		return body
	}
	id := strings.TrimSpace(requestID)
	if raw, ok := value["id"].(string); ok && strings.TrimSpace(raw) != "" {
		id = strings.TrimSpace(raw)
	}
	if id == "" {
		return body
	}
	changed := false
	if _, ok := value["polling_url"].(string); ok {
		if proxy := openRouterVideoProxyURL(c, id, "", ""); proxy != "" {
			value["polling_url"] = proxy
			changed = true
		}
	}
	rewriteURLArray := func(key string) {
		items, ok := value[key].([]any)
		if !ok {
			return
		}
		for i, raw := range items {
			if _, ok := raw.(string); !ok {
				continue
			}
			proxy := openRouterVideoProxyURL(c, id, "content", strconv.Itoa(i))
			if proxy == "" {
				continue
			}
			items[i] = proxy
			changed = true
		}
		value[key] = items
	}
	rewriteURLArray("urls")
	rewriteURLArray("unsigned_urls")
	if !changed {
		return body
	}
	rewritten, err := json.Marshal(value)
	if err != nil {
		return body
	}
	return rewritten
}

func openRouterVideoResponseCompleted(body []byte) bool {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(gjson.GetBytes(body, "status").String()), "completed") {
		return true
	}
	return false
}

func openRouterVideoResponseHasOutputs(body []byte) bool {
	if len(body) == 0 || !gjson.ValidBytes(body) {
		return false
	}
	for _, key := range []string{"unsigned_urls", "urls"} {
		if values := gjson.GetBytes(body, key); values.IsArray() && len(values.Array()) > 0 {
			return true
		}
	}
	return false
}

func openRouterVideoResponseID(body []byte, fallback string) string {
	id := strings.TrimSpace(gjson.GetBytes(body, "id").String())
	if id == "" {
		id = strings.TrimSpace(fallback)
	}
	return id
}

func openRouterVideoModel(body []byte) string {
	return strings.TrimSpace(gjson.GetBytes(body, "model").String())
}

func openRouterVideoUsageCost(body []byte) *float64 {
	cost := gjson.GetBytes(body, "usage.cost")
	if cost.Type != gjson.Number {
		return nil
	}
	value := cost.Float()
	if value < 0 {
		return nil
	}
	return &value
}

// openRouterVideoJobErrorMessage only reads the structured error field of a
// status response. A successful status may contain a normal top-level message;
// that must not become the persisted job error.
func openRouterVideoJobErrorMessage(body []byte) string {
	for _, path := range []string{"error.message", "error"} {
		if msg := strings.TrimSpace(gjson.GetBytes(body, path).String()); msg != "" {
			return msg
		}
	}
	return ""
}

// openRouterVideoDefaultBillingResolution 返回 OpenRouter 视频模型未指定 resolution
// 时的计费默认值。Wan 3.0 官方默认 1080p；Muse Video 2 只支持 720p；Seedance 2.5
// 未声明默认分辨率，继续由现有 480p 兜底并要求调用方显式传 resolution。
func openRouterVideoDefaultBillingResolution(model string) string {
	switch strings.ToLower(strings.TrimSpace(model)) {
	case "alibaba/wan-3.0", "alibaba/wan-3.0-prime":
		return VideoBillingResolution1080P
	case "meta/muse-video-2":
		return VideoBillingResolution720P
	default:
		return ""
	}
}

func openRouterVideoUpstreamErrorMessage(body []byte) string {
	for _, path := range []string{"error.message", "error", "message"} {
		if msg := strings.TrimSpace(gjson.GetBytes(body, path).String()); msg != "" {
			return msg
		}
	}
	return ""
}

// ForwardOpenRouterVideo forwards one OpenRouter video lifecycle call. It deliberately
// does not reuse xAI's /videos/generations response shape: OpenRouter returns a
// 202 receipt with polling_url, uses status=completed, and exposes urls/unsigned_urls.
func (s *OpenAIGatewayService) ForwardOpenRouterVideo(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	endpoint GrokMediaEndpoint,
	requestID string,
	body []byte,
) (*OpenAIForwardResult, error) {
	startTime := time.Now()
	if account == nil || !account.IsOpenRouter() {
		return nil, fmt.Errorf("openrouter video requires an openrouter account")
	}
	base, err := openRouterVideoBaseURL(account)
	if err != nil {
		return nil, err
	}
	base, err = s.validateUpstreamBaseURL(base)
	if err != nil {
		return nil, err
	}
	if endpoint == OpenRouterVideoEndpointContent {
		return s.forwardOpenRouterVideoContent(ctx, c, account, base, requestID, startTime)
	}
	token := strings.TrimSpace(account.GetOpenAIProtocolAPIKey())
	if token == "" {
		return nil, fmt.Errorf("openrouter video account %d missing api key", account.ID)
	}
	target, err := openRouterVideoTargetURL(base, endpoint, requestID, "")
	if err != nil {
		return nil, err
	}
	requestInfo := GrokMediaRequestInfo{}
	upstreamModel := ""
	contentType := ""
	var outboundBody []byte
	if endpoint == OpenRouterVideoEndpointCreate {
		requestInfo = ParseGrokMediaRequest(c.GetHeader("Content-Type"), body)
		upstreamModel = strings.TrimSpace(account.GetMappedModel(requestInfo.Model))
		if upstreamModel == "" {
			upstreamModel = requestInfo.Model
		}
		outboundBody = body
		if gjson.ValidBytes(outboundBody) && upstreamModel != "" && upstreamModel != requestInfo.Model {
			outboundBody, err = sjson.SetBytes(outboundBody, "model", upstreamModel)
			if err != nil {
				return nil, fmt.Errorf("rewrite openrouter video mapped model: %w", err)
			}
		}
		contentType = strings.TrimSpace(c.GetHeader("Content-Type"))
		if contentType == "" {
			contentType = "application/json"
		}
	}
	var reader io.Reader
	if outboundBody != nil {
		reader = bytes.NewReader(outboundBody)
	}
	upstreamCtx, releaseUpstreamCtx := detachUpstreamContext(ctx)
	defer releaseUpstreamCtx()
	req, err := http.NewRequestWithContext(upstreamCtx, endpoint.httpMethod(), target, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if endpoint == OpenRouterVideoEndpointCreate {
		req.Header.Set("Content-Type", contentType)
	}
	account.ApplyHeaderOverrides(req.Context(), req.Header)
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	upstreamStart := time.Now()
	resp, err := s.httpUpstream.Do(req, proxyURL, account.ID, account.Concurrency)
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, time.Since(upstreamStart).Milliseconds())
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 400 {
		return s.handleOpenRouterVideoErrorResponse(ctx, c, account, resp, requestInfo.Model)
	}
	respBody, err := ReadUpstreamResponseBody(resp.Body, s.cfg, c, openAITooLargeError)
	if err != nil {
		return nil, err
	}
	if endpoint == OpenRouterVideoEndpointCreate {
		if id := strings.TrimSpace(gjson.GetBytes(respBody, "id").String()); id == "" {
			return nil, fmt.Errorf("openrouter video create response missing id")
		}
	}
	if endpoint == OpenRouterVideoEndpointCreate || endpoint == OpenRouterVideoEndpointStatus {
		respBody = rewriteOpenRouterVideoResponse(respBody, c, openRouterVideoResponseID(respBody, requestID))
	}
	writeGrokMediaResponse(c, resp, respBody, s.responseHeaderFilter)

	result := &OpenAIForwardResult{
		RequestID:       firstNonEmpty(resp.Header.Get("x-request-id"), resp.Header.Get("request-id")),
		UpstreamHeaders: resp.Header,
		ResponseHeaders: resp.Header.Clone(),
		Duration:        time.Since(startTime),
	}
	if endpoint == OpenRouterVideoEndpointCreate {
		result.ResponseID = openRouterVideoResponseID(respBody, "")
		result.Model = requestInfo.Model
		result.BillingModel = requestInfo.Model
		result.UpstreamModel = upstreamModel
		result.VideoStatus = strings.TrimSpace(gjson.GetBytes(respBody, "status").String())
		resolution := requestInfo.Resolution
		if strings.TrimSpace(gjson.GetBytes(body, "resolution").String()) == "" {
			if defaultResolution := openRouterVideoDefaultBillingResolution(upstreamModel); defaultResolution != "" {
				resolution = defaultResolution
			}
		}
		result.VideoResolution = NormalizeVideoBillingResolutionOrDefault(resolution)
		result.VideoDurationSeconds = NormalizeVideoBillingDurationSecondsOrDefault(requestInfo.DurationSeconds)
	}
	if endpoint == OpenRouterVideoEndpointStatus {
		result.ResponseID = openRouterVideoResponseID(respBody, requestID)
		result.VideoStatus = strings.TrimSpace(gjson.GetBytes(respBody, "status").String())
		result.VideoErrorMessage = openRouterVideoJobErrorMessage(respBody)
		if openRouterVideoResponseCompleted(respBody) && openRouterVideoResponseHasOutputs(respBody) {
			result.VideoCount = 1
		}
		result.Model = openRouterVideoModel(respBody)
	}
	if cost := openRouterVideoUsageCost(respBody); cost != nil {
		result.VideoUpstreamCostUSD = cost
	}
	return result, nil
}

func (s *OpenAIGatewayService) forwardOpenRouterVideoContent(
	ctx context.Context,
	c *gin.Context,
	account *Account,
	base string,
	requestID string,
	startTime time.Time,
) (*OpenAIForwardResult, error) {
	token := strings.TrimSpace(account.GetOpenAIProtocolAPIKey())
	if token == "" {
		return nil, fmt.Errorf("openrouter video account %d missing api key", account.ID)
	}
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return nil, fmt.Errorf("openrouter video request id is required")
	}
	proxyURL := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxyURL = account.Proxy.URL()
	}
	// Content may be requested after completion; read the status first so content-only
	// clients still get the same one-shot completion billing as status polling.
	statusTarget, err := openRouterVideoTargetURL(base, OpenRouterVideoEndpointStatus, requestID, "")
	if err != nil {
		return nil, err
	}
	statusReq, err := http.NewRequestWithContext(ctx, http.MethodGet, statusTarget, nil)
	if err != nil {
		return nil, err
	}
	statusReq.Header.Set("Authorization", "Bearer "+token)
	statusReq.Header.Set("Accept", "application/json")
	account.ApplyHeaderOverrides(statusReq.Context(), statusReq.Header)
	statusResp, err := s.httpUpstream.Do(statusReq, proxyURL, account.ID, account.Concurrency)
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	if statusResp.StatusCode >= 400 {
		defer func() { _ = statusResp.Body.Close() }()
		return s.handleOpenRouterVideoErrorResponse(ctx, c, account, statusResp, "")
	}
	statusBody, readErr := ReadUpstreamResponseBody(statusResp.Body, s.cfg, c, openAITooLargeError)
	_ = statusResp.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	index := ""
	if c != nil && c.Request != nil && c.Request.URL != nil {
		index = strings.TrimSpace(c.Request.URL.Query().Get("index"))
	}
	contentTarget, err := openRouterVideoTargetURL(base, OpenRouterVideoEndpointContent, requestID, index)
	if err != nil {
		return nil, err
	}
	contentReq, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(ctx), http.MethodGet, contentTarget, nil)
	if err != nil {
		return nil, err
	}
	contentReq.Header.Set("Accept", "*/*")
	contentReq.Header.Set("Authorization", "Bearer "+token)
	account.ApplyHeaderOverrides(contentReq.Context(), contentReq.Header)
	if c != nil && c.Request != nil {
		if rangeHeader := strings.TrimSpace(c.GetHeader("Range")); rangeHeader != "" {
			contentReq.Header.Set("Range", rangeHeader)
		}
	}
	contentResp, err := s.httpUpstream.Do(contentReq, proxyURL, account.ID, account.Concurrency)
	if err != nil {
		return nil, s.handleOpenAIUpstreamTransportError(ctx, c, account, err, false)
	}
	defer func() { _ = contentResp.Body.Close() }()
	if contentResp.StatusCode >= 300 && contentResp.StatusCode < 400 {
		return nil, fmt.Errorf("openrouter video content redirect is not allowed")
	}
	if contentResp.StatusCode >= 400 {
		return s.handleOpenRouterVideoErrorResponse(ctx, c, account, contentResp, "")
	}
	if err := writeGrokMediaContentResponse(c, contentResp); err != nil {
		return nil, err
	}
	result := &OpenAIForwardResult{
		RequestID:       firstNonEmpty(contentResp.Header.Get("x-request-id"), contentResp.Header.Get("request-id")),
		UpstreamHeaders: contentResp.Header,
		ResponseHeaders: contentResp.Header.Clone(),
		ResponseID:      requestID,
		Duration:        time.Since(startTime),
	}
	if openRouterVideoResponseCompleted(statusBody) && openRouterVideoResponseHasOutputs(statusBody) {
		result.VideoCount = 1
	}
	result.Model = openRouterVideoModel(statusBody)
	result.VideoStatus = strings.TrimSpace(gjson.GetBytes(statusBody, "status").String())
	result.VideoErrorMessage = openRouterVideoJobErrorMessage(statusBody)
	result.VideoUpstreamCostUSD = openRouterVideoUsageCost(statusBody)
	return result, nil
}

func (s *OpenAIGatewayService) handleOpenRouterVideoErrorResponse(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, requestedModel string) (*OpenAIForwardResult, error) {
	body := s.readUpstreamErrorBody(resp)
	upstreamMsg := openRouterVideoUpstreamErrorMessage(body)
	if upstreamMsg == "" {
		upstreamMsg = fmt.Sprintf("OpenRouter upstream returned status %d", resp.StatusCode)
	}
	if failoverErr := s.failoverOpenAIUpstreamHTTPError(ctx, c, account, resp, body, upstreamMsg, requestedModel); failoverErr != nil {
		return nil, failoverErr
	}
	writeGrokMediaResponse(c, resp, body, s.responseHeaderFilter)
	return nil, fmt.Errorf("openrouter video upstream status %d: %s", resp.StatusCode, upstreamMsg)
}
