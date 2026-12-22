//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDSHNativeGateway(t *testing.T) {
	ctx := context.Background()
	r := miniredis.RunT(t)
	settings := newDSHSettings()
	settings.dsh.redis = redis.NewClient(&redis.Options{Addr: r.Addr()})
	defer settings.dsh.redis.Close()
	d := DefaultDSHConfig()
	d.Mode = "enhanced"
	d.ThresholdMB = 5
	d.UserIDs = []int64{13}
	require.NoError(t, settings.SetDSHConfig(ctx, 1, d))
	upstream := &httpUpstreamRecorder{responses: []*http.Response{nativeAnthropicStreamResponse(), nativeAnthropicStreamResponse()}}
	svc := &OpenAIGatewayService{cfg: rawChatCompletionsTestConfig(), settingService: settings, httpUpstream: upstream}
	account := nativeAnthropicTestAccount()
	account.Platform = PlatformDeepseek
	const root = `{"model":"deepseek-flash","stream":true,"messages":[`
	user := func(text string) string {
		data, _ := json.Marshal(text)
		return `{"role":"user","content":[{"type":"text","text":` + string(data) + `}]}`
	}
	prefix := root + user(strings.Repeat("old ", 1320000)) + `,{"role":"assistant","content":[{"type":"text","text":"first"}]},` + user("recent quote") + `,{"role":"assistant","content":[{"type":"text","text":"answer"}]},`
	regular := []byte(prefix + user("continue") + "]}")
	summary := []byte(prefix + user("You are performing a CONTEXT CHECKPOINT COMPACTION. Create a handoff summary for another LLM that will resume the task.") + "]}")
	makeContext := func(body []byte, compact bool) (*gin.Context, *httptest.ResponseRecorder) {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("POST", "/v1/messages", bytes.NewReader(body))
		c.Request.Header.Set("User-Agent", "deepseek-harness/0.3.0-rc.4 dsh-profile/headless")
		c.Request.Header.Set("x-deepseek-harness-session-id", "session")
		if compact {
			c.Request.Header.Set("x-deepseek-harness-compact", "1")
		}
		gid := int64(1)
		c.Set("api_key", &APIKey{ID: 3, UserID: 13, GroupID: &gid, Group: &Group{ID: 1, Platform: PlatformDeepseek}})
		return c, w
	}
	c, _ := makeContext(regular, false)
	_, err := svc.ForwardAsAnthropic(ctx, c, account, regular, "", "")
	require.ErrorIs(t, err, ErrDSHCompactionRequired)
	require.Empty(t, upstream.requests)
	require.NotContains(t, r.Dump(), "recent quote")
	_, attempt, err := svc.beginDSH(ctx, c, account, regular)
	require.NoError(t, err)
	require.Nil(t, attempt)
	c, _ = makeContext(summary, true)
	getAPIKeyFromContext(c).ID = 99
	_, attempt, err = svc.beginDSH(ctx, c, account, summary)
	require.NoError(t, err)
	require.Nil(t, attempt)
	c, w := makeContext(summary, true)
	res, err := svc.ForwardAsAnthropic(ctx, c, account, summary, "", "")
	require.NoError(t, err)
	require.Equal(t, 16, res.Usage.OutputTokens)
	require.NotContains(t, string(upstream.lastBody), "recent quote")
	require.Contains(t, w.Body.String(), "recent quote")
	var q string
	for _, line := range strings.Split(w.Body.String(), "\n") {
		text := gjson.Get(strings.TrimPrefix(line, "data: "), "delta.text").Str
		if strings.Contains(text, "recent quote") {
			q = text
		}
	}
	require.NotEmpty(t, q)
	encoded, _ := json.Marshal(q)
	retry := []byte(root + `{"role":"user","content":[{"type":"text","text":"<compacted-summary>"},{"type":"text","text":"pong"},{"type":"text","text":` + string(encoded) + `},{"type":"text","text":"</compacted-summary>"},{"type":"text","text":"continue"}]}]}`)
	c, _ = makeContext(retry, false)
	_, err = svc.ForwardAsAnthropic(ctx, c, account, retry, "", "")
	require.NoError(t, err)
	stats := settings.DSHStats(ctx, 1)
	require.Equal(t, "1", stats["triggered"])
	require.Equal(t, "1", stats["summaries"])
	require.Equal(t, "1", stats["confirmed"])
	require.NotContains(t, r.Dump(), "recent quote")
}
