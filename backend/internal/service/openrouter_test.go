//go:build unit

package service

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOpenRouterProviderProfile(t *testing.T) {
	profile := LookupProviderProfile(PlatformOpenRouter)
	require.NotNil(t, profile)
	require.Equal(t, ProviderRoutingByModel, profile.Routing)
	require.True(t, profile.ModelCatalog)
	require.Equal(t, DefaultOpenRouterTestModel, profile.DefaultTestModel)
	require.Equal(t, DefaultOpenRouterBaseURL, profile.DefaultBaseURL(AccountModePayG, APIProtocolChatCompletions))
	require.Equal(t, DefaultOpenRouterBaseURL, profile.DefaultBaseURL(AccountModePayG, APIProtocolResponses))
	require.Equal(t, DefaultOpenRouterAnthropicBaseURL, profile.DefaultBaseURL(AccountModePayG, APIProtocolAnthropic))
	require.True(t, profile.SupportsProtocol(AccountModePayG, APIProtocolResponses))

	account := &Account{Platform: PlatformOpenRouter, Type: AccountTypeAPIKey}
	require.True(t, account.IsOpenRouter())
	require.True(t, account.IsOpenAICompatible())
	require.True(t, account.IsMultiProtocolAPIKey())
	require.True(t, account.routesByModel())
	require.Equal(t, DefaultOpenRouterTestModel, account.providerDefaultTestModel())
}

func TestOpenRouterAdaptiveBaseURLsAndStatelessResponses(t *testing.T) {
	account := &Account{Platform: PlatformOpenRouter, Type: AccountTypeAPIKey, Credentials: map[string]any{
		"api_key":      "sk-or-test",
		"api_protocol": APIProtocolAdaptive,
	}}
	require.Equal(t, DefaultOpenRouterBaseURL, account.GetOpenAIBaseURL())
	require.Equal(t, DefaultOpenRouterBaseURL, account.GetCNProtocolBaseURL(APIProtocolResponses))
	require.Equal(t, DefaultOpenRouterAnthropicBaseURL, account.GetCNProtocolBaseURL(APIProtocolAnthropic))
	require.True(t, account.UsesNativeCNResponses())

	body, err := normalizeDeepSeekResponsesRequestBody(account, []byte(`{
		"model":"openai/gpt-5.2",
		"input":"hello",
		"store":true,
		"previous_response_id":"resp_previous"
	}`))
	require.NoError(t, err)
	require.Contains(t, string(body), `"store":false`)
	require.NotContains(t, string(body), "previous_response_id")
}

func TestOpenRouterAnthropicUsesBearerAuth(t *testing.T) {
	account := &Account{Platform: PlatformOpenRouter, Type: AccountTypeAPIKey}
	header := http.Header{}
	setAnthropicAPIKeyAuthHeader(header, account, "sk-or-test", DefaultOpenRouterAnthropicBaseURL)
	require.Equal(t, "Bearer sk-or-test", header.Get("Authorization"))
	require.Empty(t, header.Get("x-api-key"))

	relayHeader := http.Header{}
	setAnthropicAPIKeyAuthHeader(relayHeader, account, "sk-or-test", "https://relay.example.com/api")
	require.Equal(t, "sk-or-test", relayHeader.Get("x-api-key"))
	require.Empty(t, relayHeader.Get("Authorization"))

	// 自定义中转可按账号 extra 切换 Bearer；官方域名仍强制 Bearer。
	relayAccount := &Account{Platform: PlatformOpenRouter, Type: AccountTypeAPIKey, Extra: map[string]any{
		anthropicAPIKeyAuthSchemeExtraKey: AnthropicAPIKeyAuthSchemeAuthorizationBearer,
	}}
	bearerRelayHeader := http.Header{}
	setAnthropicAPIKeyAuthHeader(bearerRelayHeader, relayAccount, "sk-or-test", "https://relay.example.com/api")
	require.Equal(t, "Bearer sk-or-test", bearerRelayHeader.Get("Authorization"))
	require.Empty(t, bearerRelayHeader.Get("x-api-key"))
}
