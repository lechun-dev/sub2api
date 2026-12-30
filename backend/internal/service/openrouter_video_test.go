//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func openRouterVideoTestAccount() *Account {
	return &Account{
		ID:          7001,
		Name:        "openrouter-video",
		Platform:    PlatformOpenRouter,
		Type:        AccountTypeAPIKey,
		Status:      StatusActive,
		Concurrency: 1,
		Credentials: map[string]any{"api_key": "sk-or-video-test"},
	}
}

func openRouterVideoTestContext(method, path string) (*gin.Context, *httptest.ResponseRecorder) {
	c, rec := newTestContext()
	c.Request = httptest.NewRequest(method, path, nil)
	c.Request.Host = "sub2api.example"
	c.Request.Header.Set("X-Forwarded-Host", "sub2api.example")
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	return c, rec
}

func openRouterVideoTestService(responses ...*http.Response) (*OpenAIGatewayService, *httpUpstreamRecorder) {
	upstream := &httpUpstreamRecorder{responses: responses}
	return &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), httpUpstream: upstream}, upstream
}

func openRouterJSONResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}, "x-request-id": []string{"or-req"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestOpenRouterVideoCreateForwardsAndRewritesPollingURL(t *testing.T) {
	svc, upstream := openRouterVideoTestService(openRouterJSONResponse(http.StatusAccepted, `{"id":"job-1","polling_url":"https://openrouter.ai/api/v1/videos/job-1","status":"pending"}`))
	account := openRouterVideoTestAccount()
	account.Credentials["model_mapping"] = map[string]any{"veo": "google/veo-3.1"}
	c, rec := openRouterVideoTestContext(http.MethodPost, "/v1/videos")
	c.Request.Header.Set("Content-Type", "application/json")

	result, err := svc.ForwardOpenRouterVideo(c.Request.Context(), c, account, OpenRouterVideoEndpointCreate, "", []byte(`{"model":"veo","prompt":"waves","resolution":"720p","duration":6}`))
	require.NoError(t, err)
	require.Len(t, upstream.requests, 1)
	require.Equal(t, "https://openrouter.ai/api/v1/videos", upstream.requests[0].URL.String())
	require.Equal(t, http.MethodPost, upstream.requests[0].Method)
	require.Equal(t, "Bearer sk-or-video-test", upstream.requests[0].Header.Get("Authorization"))
	require.Equal(t, "google/veo-3.1", gjson.GetBytes(upstream.bodies[0], "model").String())
	require.Equal(t, "job-1", result.ResponseID)
	require.Equal(t, "720p", result.VideoResolution)
	require.Equal(t, 6, result.VideoDurationSeconds)
	require.Equal(t, "https://sub2api.example/v1/videos/job-1", gjson.Get(rec.Body.String(), "polling_url").String())
}

func TestOpenRouterVideoStatusBillsCompletedJobAndRewritesContentURLs(t *testing.T) {
	statusBody := `{"id":"job-1","polling_url":"https://openrouter.ai/api/v1/videos/job-1","status":"completed","unsigned_urls":["https://eu.openrouter.ai/api/v1/videos/job-1/content?index=0"],"urls":["https://cdn.openrouter.ai/signed.mp4"],"usage":{"cost":0.5}}`
	svc, upstream := openRouterVideoTestService(openRouterJSONResponse(http.StatusOK, statusBody))
	account := openRouterVideoTestAccount()
	c, rec := openRouterVideoTestContext(http.MethodGet, "/v1/videos/job-1")

	result, err := svc.ForwardOpenRouterVideo(c.Request.Context(), c, account, OpenRouterVideoEndpointStatus, "job-1", nil)
	require.NoError(t, err)
	require.Len(t, upstream.requests, 1)
	require.Equal(t, "https://openrouter.ai/api/v1/videos/job-1", upstream.requests[0].URL.String())
	require.Equal(t, "Bearer sk-or-video-test", upstream.requests[0].Header.Get("Authorization"))
	require.Equal(t, 1, result.VideoCount)
	require.NotNil(t, result.VideoUpstreamCostUSD)
	require.InDelta(t, 0.5, *result.VideoUpstreamCostUSD, 1e-12)
	require.Equal(t, "https://sub2api.example/v1/videos/job-1", gjson.Get(rec.Body.String(), "polling_url").String())
	require.Equal(t, "https://sub2api.example/v1/videos/job-1/content?index=0", gjson.Get(rec.Body.String(), "unsigned_urls.0").String())
	require.Equal(t, "https://sub2api.example/v1/videos/job-1/content?index=0", gjson.Get(rec.Body.String(), "urls.0").String())
}

func TestOpenRouterVideoContentFetchesStatusThenStreamsBytes(t *testing.T) {
	statusBody := `{"id":"job-1","status":"completed","unsigned_urls":["https://openrouter.ai/api/v1/videos/job-1/content?index=0"],"usage":{"cost":0.25}}`
	svc, upstream := openRouterVideoTestService(
		openRouterJSONResponse(http.StatusOK, statusBody),
		&http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"video/mp4"}}, Body: io.NopCloser(strings.NewReader("video-bytes"))},
	)
	account := openRouterVideoTestAccount()
	c, rec := openRouterVideoTestContext(http.MethodGet, "/v1/videos/job-1/content?index=0")

	result, err := svc.ForwardOpenRouterVideo(c.Request.Context(), c, account, OpenRouterVideoEndpointContent, "job-1", nil)
	require.NoError(t, err)
	require.Len(t, upstream.requests, 2)
	require.Equal(t, "https://openrouter.ai/api/v1/videos/job-1", upstream.requests[0].URL.String())
	require.Equal(t, "https://openrouter.ai/api/v1/videos/job-1/content?index=0", upstream.requests[1].URL.String())
	require.Equal(t, "Bearer sk-or-video-test", upstream.requests[1].Header.Get("Authorization"))
	require.Equal(t, 1, result.VideoCount)
	require.Equal(t, "video-bytes", rec.Body.String())
	require.NotNil(t, result.VideoUpstreamCostUSD)
	require.InDelta(t, 0.25, *result.VideoUpstreamCostUSD, 1e-12)
}

func TestOpenRouterVideoUpstreamCostOverridesLocalVideoPricing(t *testing.T) {
	cost := 0.75
	result := &OpenAIForwardResult{
		VideoCount:           1,
		VideoUpstreamCostUSD: &cost,
	}
	got, err := (&OpenAIGatewayService{}).calculateOpenAIRecordUsageCost(
		context.Background(), result, nil, nil,
		1, 1, 1.5, 1, UsageTokens{}, "", nil, false, time.Now(),
	)
	require.NoError(t, err)
	require.NotNil(t, got)
	require.InDelta(t, 0.75, got.TotalCost, 1e-12)
	require.InDelta(t, 1.125, got.ActualCost, 1e-12)
	require.Equal(t, string(BillingModeVideo), got.BillingMode)
}

func TestOpenRouterVideoModelsListsVideoCatalog(t *testing.T) {
	svc, upstream := openRouterVideoTestService(openRouterJSONResponse(http.StatusOK, `{"data":[{"id":"google/veo-3.1"}]}`))
	account := openRouterVideoTestAccount()
	c, _ := openRouterVideoTestContext(http.MethodGet, "/v1/videos/models")

	_, err := svc.ForwardOpenRouterVideo(c.Request.Context(), c, account, OpenRouterVideoEndpointModels, "", nil)
	require.NoError(t, err)
	require.Len(t, upstream.requests, 1)
	require.Equal(t, http.MethodGet, upstream.requests[0].Method)
	require.Equal(t, "https://openrouter.ai/api/v1/videos/models", upstream.requests[0].URL.String())
	require.Equal(t, "Bearer sk-or-video-test", upstream.requests[0].Header.Get("Authorization"))
}

func TestOpenRouterVideoModelPricingKeysSupportConfirmedModels(t *testing.T) {
	prices := NormalizeVideoModelPrices(map[string]map[string]float64{
		"alibaba/wan-3.0":        {"480p": 0.02, "720p": 0.04, "1080p": 0.08},
		"meta/muse-video-2":      {"720p": 0.06},
		"bytedance/seedance-2.5": {"480p": 0.07},
	})
	require.Equal(t, 0.02, *LookupVideoModelPrice(prices, "alibaba/wan-3.0", "480p"))
	require.Equal(t, 0.04, *LookupVideoModelPrice(prices, "alibaba/wan-3.0", "720p"))
	require.Equal(t, 0.08, *LookupVideoModelPrice(prices, "alibaba/wan-3.0", "1080p"))
	require.Equal(t, 0.06, *LookupVideoModelPrice(prices, "meta/muse-video-2", "720p"))
	require.Equal(t, 0.07, *LookupVideoModelPrice(prices, "bytedance/seedance-2.5", "480p"))
}

func TestOpenRouterVideoBillingResolutionDefaultsForModels(t *testing.T) {
	svc, _ := openRouterVideoTestService(openRouterJSONResponse(http.StatusAccepted, `{"id":"job-1","polling_url":"https://openrouter.ai/api/v1/videos/job-1","status":"pending"}`))
	account := openRouterVideoTestAccount()
	c, _ := openRouterVideoTestContext(http.MethodPost, "/v1/videos")
	c.Request.Header.Set("Content-Type", "application/json")
	result, err := svc.ForwardOpenRouterVideo(c.Request.Context(), c, account, OpenRouterVideoEndpointCreate, "", []byte(`{"model":"alibaba/wan-3.0","prompt":"waves","duration":5}`))
	require.NoError(t, err)
	require.Equal(t, VideoBillingResolution1080P, result.VideoResolution)
	require.Equal(t, 5, result.VideoDurationSeconds)

	// Muse Video 2 仅支持 720p；Seedance 2.5 没有公开默认分辨率，保留 480p 兜底并要求显式传 resolution。
	require.Equal(t, VideoBillingResolution720P, openRouterVideoDefaultBillingResolution("meta/muse-video-2"))
	require.Equal(t, "", openRouterVideoDefaultBillingResolution("bytedance/seedance-2.5"))
	require.Equal(t, 30, NormalizeVideoBillingDurationSecondsOrDefault(30))
}
