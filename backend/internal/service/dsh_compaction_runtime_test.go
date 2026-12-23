//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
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
	require.Equal(t, "1", stats["confirmed_enhanced"])
	require.Equal(t, "1", stats["enhanced_large"])
	require.Equal(t, "1", stats["enhanced_eligible"])
	require.Equal(t, stats["retained_bytes"], stats["enhanced_retained_bytes"])
	require.NotEmpty(t, stats["retained_history_bytes"])
	require.NotContains(t, r.Dump(), "recent quote")
}

func TestDSHShadowCoverage(t *testing.T) {
	ctx := context.Background()
	r := miniredis.RunT(t)
	settings := newDSHSettings()
	settings.dsh.redis = redis.NewClient(&redis.Options{Addr: r.Addr()})
	defer settings.dsh.redis.Close()
	svc := &OpenAIGatewayService{settingService: settings}
	account := &Account{Platform: PlatformDeepseek}
	gid := int64(1)
	cfg := DefaultDSHConfig()
	require.Equal(t, 2048, cfg.MaxRetainKB)
	cfg.Mode = "shadow"
	cfg.ThresholdMB = 5
	cfg.UserIDs = []int64{13}
	cfg.Statistics = false
	require.Error(t, cfg.Validate())
	cfg.Statistics = true
	require.NoError(t, settings.SetDSHConfig(ctx, gid, cfg))
	body := []byte(`{"model":"deepseek-flash","stream":true,"messages":[{"role":"user","content":[{"type":"text","text":"` + strings.Repeat("x", 5<<20) + `"}]},{"role":"assistant","content":[{"type":"text","text":"old"}]},{"role":"user","content":[{"type":"text","text":"new"}]},{"role":"assistant","content":[{"type":"thinking","thinking":"private"},{"type":"text","text":"result"}]},{"role":"user","content":[{"type":"text","text":"continue"}]}]}`)
	makeRequest := func(v string) *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
		c.Request.Header.Set("User-Agent", "deepseek-harness/"+v+" dsh-profile/headless")
		c.Request.Header.Set("x-deepseek-harness-session-id", "session")
		c.Set("api_key", &APIKey{ID: 3, UserID: 13, GroupID: &gid, Group: &Group{ID: gid, Platform: PlatformDeepseek}})
		return c
	}
	pass := func(c *gin.Context, b []byte) {
		out, a, err := svc.beginDSH(ctx, c, account, b)
		require.NoError(t, err)
		require.Nil(t, a)
		require.Same(t, &b[0], &out[0])
		require.False(t, c.Writer.Written())
	}
	for _, version := range []string{"0.3.0-rc.2", "0.3.0-rc.3", "0.3.0-rc.4", "0.2.1", "0.3.0-rc.5", "0.3.0-rc.40"} {
		c := makeRequest(version)
		pass(c, body)
		pass(c, body)
	}
	c := makeRequest("0.3.0-rc.3")
	c.Request.Header.Del("x-deepseek-harness-session-id")
	pass(c, body)
	c = makeRequest("0.3.0-rc.4")
	c.Request.Header.Set("x-deepseek-harness-compact", "1")
	pass(c, body)
	c = makeRequest("0.3.0-rc.4")
	getAPIKeyFromContext(c).UserID = 77
	pass(c, body)
	pass(makeRequest("0.3.0-rc.3"), body[:5<<20])
	pass(makeRequest("0.3.0-rc.3"), bytes.Replace(body, []byte(`"type":"text","text":"continue"`), []byte(`"type":"tool_result","content":"out"`), 1))
	svc.ObserveDSHUnsupported(ctx, makeRequest("0.3.0-rc.3"), body, true)
	svc.ObserveDSHUnsupported(ctx, makeRequest("0.3.0-rc.3"), body, false)
	stats := settings.DSHStats(ctx, gid)
	for key, want := range map[string]string{
		"large": "10", "eligible": "6", "skip_session": "1",
		"skip_active_tool": "1", "skip_protocol": "2", "thinking": "10",
		"tools": "1", "version:0.3.0-rc.5": "1", "version:0.3.0-rc.40": "1",
		"version:0.2.1": "1", "version:0.3.0-rc.2": "1", "version:0.3.0-rc.3": "5",
		"version:0.3.0-rc.4": "1", "chat": "1", "messages_other": "1",
	} {
		require.Equal(t, want, stats["shadow_"+key], key)
	}
	require.NotEmpty(t, stats["shadow_estimated_bytes"])
	require.NotContains(t, stats, "triggered")
	require.Equal(t, []string{dshStatsKey(gid)}, r.Keys())
	require.NotContains(t, r.Dump(), "private")
	cfg.Mode = "enhanced"
	require.NoError(t, settings.SetDSHConfig(ctx, gid, cfg))
	require.NotContains(t, stats, "shadow_skip_version")
	for _, version := range []string{"0.2.0-rc.2", "0.3.0-rc.5", "1.1.0", "dev-build", "0.2.1-rc.5", "0.3.0-rc.2", "0.3.0-rc.3", "0.3.0-rc.4"} {
		_, _, err := svc.beginDSH(ctx, makeRequest(version), account, body)
		require.ErrorIs(t, err, ErrDSHCompactionRequired)
	}
	pass(makeRequest("0.3.0-rc.2"), body)
	c = makeRequest("0.3.0-rc.2")
	c.Request.Header.Set("x-deepseek-harness-compact", "1")
	out, attempt, err := svc.beginDSH(ctx, c, account, body)
	require.NoError(t, err)
	require.NotNil(t, attempt)
	require.Same(t, &body[0], &out[0])
	require.Empty(t, attempt.stream.Excerpt)
	attempt.sent = int64(len(body))
	attempt.finish(&OpenAIForwardResult{}, nil)
	stats = settings.DSHStats(ctx, gid)
	for key, want := range map[string]string{
		"enhanced_large": "9", "enhanced_eligible": "8", "enhanced_version:0.2.1-rc.5": "1",
		"enhanced_version:0.2.0-rc.2": "1", "enhanced_other": "1", "enhanced_skip_cooldown": "1",
		"triggered": "8", "triggered_enhanced": "8", "shadow_large": "10",
		"fallback": "1", "skipped_mismatch": "1",
	} {
		require.Equal(t, want, stats[key], key)
	}
	require.NotContains(t, stats, "enhanced_skip_version")
	require.NotContains(t, r.Dump(), "dev-build")
	settings.dsh.redis = nil
	pass(makeRequest("0.3.0-rc.3"), body)
}

func TestDSHNativeToolFallbackLifecycle(t *testing.T) {
	ctx := context.Background()
	r := miniredis.RunT(t)
	settings := newDSHSettings()
	settings.dsh.redis = redis.NewClient(&redis.Options{Addr: r.Addr()})
	defer settings.dsh.redis.Close()
	svc := &OpenAIGatewayService{settingService: settings}
	account := &Account{Platform: PlatformDeepseek}
	gid := int64(1)
	cfg := DefaultDSHConfig()
	cfg.Mode = "shadow"
	cfg.ThresholdMB = 5
	cfg.AllUsers = true
	require.NoError(t, settings.SetDSHConfig(ctx, gid, cfg))
	const root = `{"model":"deepseek-flash","stream":true,"messages":[`
	const pair = `{"role":"assistant","content":[{"type":"tool_use","id":"t","name":"read","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"private-result"}]}]}`
	history := root + `{"role":"user","content":[{"type":"text","text":"` + strings.Repeat("a", 5<<20) + `"}]},{"role":"assistant","content":[{"type":"text","text":"ok"}]},`
	regular := []byte(history + `{"role":"user","content":[{"type":"text","text":"question"}]},` + pair)
	summary := []byte(history + `{"role":"user","content":[{"type":"text","text":"question"},{"type":"text","text":"You are performing a CONTEXT CHECKPOINT COMPACTION."}]}]}`)
	retry := []byte(root + `{"role":"user","content":[{"type":"text","text":"<compacted-summary>"},{"type":"text","text":"done"},{"type":"text","text":"</compacted-summary>"}]},` + pair)
	begin := func(body []byte, compact bool) (*dshAttempt, error) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
		c.Request.Header.Set("User-Agent", "deepseek-harness/0.9.0-rc.7 dsh-profile/desktop")
		c.Request.Header.Set("x-deepseek-harness-session-id", "test-session")
		if compact {
			c.Request.Header.Set("x-deepseek-harness-compact", "1")
		}
		c.Set("api_key", &APIKey{ID: 3, UserID: 13, GroupID: &gid, Group: &Group{ID: gid, Platform: PlatformDeepseek}})
		out, a, err := svc.beginDSH(ctx, c, account, body)
		if err == nil {
			require.Same(t, &body[0], &out[0])
		}
		return a, err
	}
	pass := func(body []byte) {
		a, err := begin(body, false)
		require.NoError(t, err)
		require.Nil(t, a)
	}
	pass(regular)
	require.Equal(t, []string{dshStatsKey(gid)}, r.Keys())
	require.Equal(t, "1", settings.DSHStats(ctx, gid)["shadow_native_tool"])
	cfg.Mode = "enhanced"
	require.NoError(t, settings.SetDSHConfig(ctx, gid, cfg))
	pass(bytes.Replace(regular, []byte(`"tool_use_id":"t"`), []byte(`"tool_use_id":"u"`), 1))
	_, err := begin(regular, false)
	require.ErrorIs(t, err, ErrDSHCompactionRequired)
	pass(regular)
	a, err := begin(summary, true)
	require.NoError(t, err)
	require.NotNil(t, a)
	require.True(t, a.ticket.Fallback)
	require.Empty(t, a.stream.Excerpt)
	a.sent = int64(len(summary))
	a.finish(&OpenAIForwardResult{}, nil)
	pass(bytes.Replace(retry, []byte("private-result"), []byte("wrong"), 1))
	a, err = begin(retry, false)
	require.NoError(t, err)
	require.NotNil(t, a)
	a.sent = int64(len(retry))
	a.finish(&OpenAIForwardResult{}, nil)
	pass(retry)
	stats := settings.DSHStats(ctx, gid)
	for k, want := range map[string]string{
		"enhanced_large": "3", "enhanced_native": "1", "enhanced_native_tool": "1",
		"enhanced_skip_active_tool": "1", "enhanced_skip_cooldown": "1",
		"triggered": "1", "triggered_fallback": "1", "summaries": "1", "fallback": "1",
		"confirmed": "1", "confirmed_fallback": "1", "retained_bytes": "0",
	} {
		require.Equal(t, want, stats[k], k)
	}
	for _, k := range []string{"skipped_mismatch", "confirmed_enhanced", "enhanced_eligible", "enhanced_skip_version", "triggered_enhanced"} {
		require.NotContains(t, stats, k)
	}
	require.NotContains(t, r.Dump(), "private-result")
}

func TestDSHBoundedVersionStats(t *testing.T) {
	r := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: r.Addr()})
	defer client.Close()
	a := dshAttempt{store: &dshRuntime{redis: client}, group: 1, stats: true}
	a.count(map[string]int64{"enhanced_version:1.0.0": 1})
	for i := 0; i < 128; i++ {
		r.HSet(dshStatsKey(1), "fixed_"+strconv.Itoa(i), "1")
	}
	a.count(map[string]int64{"enhanced_version:1.0.0": 1, "enhanced_version:1.1.0": 1, "enhanced_large": 1})
	require.Equal(t, "2", r.HGet(dshStatsKey(1), "enhanced_version:1.0.0"))
	require.Empty(t, r.HGet(dshStatsKey(1), "enhanced_version:1.1.0"))
	require.Equal(t, "1", r.HGet(dshStatsKey(1), "enhanced_other"))
	require.Equal(t, "1", r.HGet(dshStatsKey(1), "enhanced_large"))
}
