package service

import (
	"net/url"
	"strings"
)

// OpenRouter API（https://openrouter.ai/docs/api_reference/overview）是多模型聚合
// 网关，模型名带厂商前缀（例如 openai/gpt-5.2、anthropic/claude-sonnet-4.5）。
// 它提供 Chat Completions、Responses 与 Anthropic Messages 三种原生端点；Responses
// 端点是无状态的（store=true / previous_response_id 会被拒绝），所以该账号走
// 原生 Responses 时会由 normalizeDeepSeekResponsesRequestBody 归一化为无状态请求。
//
// 模型目录 /api/v1/models 为每个模型返回 endpoints 数组（/api/v1/chat/completions、
// /api/v1/messages、/api/v1/responses 等），网关据此按模型选择入站同协议端点。

const (
	// DefaultOpenRouterTestModel 是管理端连接测试未指定模型时使用的模型。
	DefaultOpenRouterTestModel = "openrouter/auto"
)

// IsOpenRouter 报告账号是否为 OpenRouter 平台账号。
func (a *Account) IsOpenRouter() bool {
	return a != nil && a.Platform == PlatformOpenRouter
}

// isOpenRouterAnthropicAuthBaseURL 判断本次实际选用的 Anthropic 上游 base 是否
// 指向 OpenRouter 官方域名。OpenRouter 的 /api/v1/messages 只接受
// Authorization: Bearer，即使账号没有显式设置 anthropic_apikey_auth_scheme
// 也必须使用 Bearer；自定义中转仍按账号配置（默认 x-api-key）。
func isOpenRouterAnthropicAuthBaseURL(raw string) bool {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" || strings.ContainsAny(raw, "?#") {
		return false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Opaque != "" || !strings.EqualFold(parsed.Scheme, "https") ||
		parsed.User != nil || parsed.ForceQuery || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	hostname := strings.ToLower(parsed.Hostname())
	return hostname == "openrouter.ai" || hostname == "www.openrouter.ai"
}
