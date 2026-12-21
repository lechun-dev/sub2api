//go:build unit

package service

import (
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
