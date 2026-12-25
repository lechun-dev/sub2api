//go:build unit

package service

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestClampAnthropicMaxTokens(t *testing.T) {
	over := []byte(`{"model":"deepseek-flash","max_tokens":256000,"messages":[]}`)
	got := clampAnthropicMaxTokens(over, 16384)
	require.Equal(t, int64(16384), gjson.GetBytes(got, "max_tokens").Int())
	require.Equal(t, int64(256000), gjson.GetBytes(over, "max_tokens").Int())

	under := []byte(`{"model":"deepseek-flash","max_tokens":8192,"messages":[]}`)
	require.Equal(t, string(under), string(clampAnthropicMaxTokens(under, 16384)))

	noMax := []byte(`{"model":"deepseek-flash","messages":[]}`)
	require.Equal(t, string(noMax), string(clampAnthropicMaxTokens(noMax, 16384)))

	// An explicit thinking budget must remain below max_tokens; leave the whole
	// request unchanged rather than synthesizing an invalid Anthropic request.
	budgeted := []byte(`{"max_tokens":256000,"thinking":{"type":"enabled","budget_tokens":32000}}`)
	require.Equal(t, string(budgeted), string(clampAnthropicMaxTokens(budgeted, 16384)))

	require.Equal(t, string(over), string(clampAnthropicMaxTokens(over, 0)))
	invalid := []byte(`{bad`)
	require.Equal(t, string(invalid), string(clampAnthropicMaxTokens(invalid, 16384)))
}

func TestForwardAsAnthropicUsesGroupMaxOutputTokens(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	settings := newDSHSettings()
	gid := int64(1)
	d := DefaultDSHConfig()
	d.MaxOutputTokens = 16384
	require.NoError(t, settings.SetDSHConfig(ctx, gid, d))
	upstream := &httpUpstreamRecorder{responses: []*http.Response{nativeAnthropicStreamResponse()}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), settingService: settings, httpUpstream: upstream}
	account := nativeAnthropicTestAccount()
	account.Platform = PlatformDeepseek
	body := []byte(`{"model":"deepseek-flash","stream":true,"max_tokens":256000,"messages":[{"role":"user","content":[{"type":"text","text":"hello"}]}]}`)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("api_key", &APIKey{ID: 3, GroupID: &gid, Group: &Group{ID: gid, Platform: PlatformDeepseek}})
	_, err := svc.ForwardAsAnthropic(ctx, c, account, body, "", "")
	require.NoError(t, err)
	require.Equal(t, int64(16384), gjson.GetBytes(upstream.lastBody, "max_tokens").Int())
}
