package dsh

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDSHPairedNativeFallback(t *testing.T) {
	const root = `{"model":"deepseek-flash","stream":true,"messages":[`
	const history = `{"role":"user","content":[{"type":"text","text":"start"}]},{"role":"assistant","content":[{"type":"text","text":"ready"}]},{"role":"user","content":[{"type":"text","text":"task"}]},`
	const checkpoint = `{"role":"user","content":[{"type":"text","text":"<compacted-summary>"},{"type":"text","text":"done"},{"type":"text","text":"</compacted-summary>"}]},`
	const calls = `{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"},{"type":"tool_use","id":"a","name":"read","input":{}},{"type":"tool_use","id":"b","name":"count","input":{}}]},`
	const results = `{"role":"user","content":[{"type":"tool_result","tool_use_id":"b","content":"out"},{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"data"}]}`
	const reminder = `,{"type":"text","text":"<system-reminder>environment</system-reminder>"}`
	const clearedContext = `,{"type":"text","text":"Current runtime context: none. Earlier runtime-context snapshots no longer apply."}`
	body := func(prefix, tail string) []byte { return []byte(root + prefix + tail + `]}]}`) }
	pair := calls + results
	plan, reason := Analyze(body(history, pair), 16, 2048)
	require.Empty(t, reason)
	require.NotNil(t, plan)
	require.Equal(t, "tool", plan.Native)
	retry := body(checkpoint, pair+reminder)
	require.True(t, plan.MatchesToolRetry(retry))
	require.False(t, plan.MatchesToolRetry(body(history, pair)))
	require.False(t, plan.MatchesToolRetry(body(checkpoint, strings.Replace(pair, "data", "unrelated", 1))))
	require.False(t, plan.MatchesToolRetry(body(checkpoint, strings.Replace(pair, "read", "other", 1))))
	require.False(t, plan.MatchesToolRetry(body(checkpoint, pair+`,{"type":"text","text":"another user request"}`)))
	require.False(t, plan.MatchesToolRetry(body(checkpoint, strings.Replace(pair, "tool_use_id", "wrong", 1))))
	clearedPlan, clearedReason := Analyze(body(history, pair+clearedContext), 16, 2048)
	require.Empty(t, clearedReason)
	require.NotNil(t, clearedPlan)
	require.Equal(t, "tool", clearedPlan.Native)
	markedResult := strings.Replace(pair, `"text":"data"`, `"text":"<system-reminder>visible tool data</system-reminder>"`, 1)
	markedPlan, markedReason := Analyze(body(history, markedResult), 16, 2048)
	require.Empty(t, markedReason)
	require.NotNil(t, markedPlan)
	require.Equal(t, "tool", markedPlan.Native)
	imageResult := strings.Replace(pair, `"text":"data"`, `"text":"data"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA=="}`, 1)
	imagePlan, imageReason := Analyze(body(history, imageResult), 16, 2048)
	require.Empty(t, imageReason)
	require.NotNil(t, imagePlan)
	require.Equal(t, "tool", imagePlan.Native)
	notification := `,{"type":"text","text":"background job bash-1 finished: ok"}`
	notificationPlan, notificationReason := Analyze(body(history, pair+notification), 16, 2048)
	require.Empty(t, notificationReason)
	require.NotNil(t, notificationPlan)
	require.Equal(t, "range", notificationPlan.Native)
	returned, q := plan.Split(retry)
	require.Same(t, &retry[0], &returned[0])
	require.Empty(t, q)
	for name, bad := range map[string]string{
		"missing":        strings.Replace(pair, `{"type":"tool_result","tool_use_id":"b","content":"out"},`, "", 1),
		"duplicate":      strings.Replace(pair, `"tool_use_id":"a"`, `"tool_use_id":"b"`, 1),
		"wrong":          strings.Replace(pair, `"tool_use_id":"a"`, `"tool_use_id":"c"`, 1),
		"image":          strings.Replace(pair, `"type":"text","text":"data"`, `"type":"image"`, 1),
		"duplicate call": strings.Replace(pair, `"id":"a"`, `"id":"b"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			p, reason := Analyze(body(history, bad), 16, 2048)
			require.Nil(t, p)
			require.Equal(t, "active_tool", reason)
		})
	}
	long := strings.Repeat("数", 10000)
	pruned := strings.Repeat("数", 4096) + `\n\n[... tool result middle pruned ...]\n\n` + strings.Repeat("数", 1024)
	p, reason := Analyze(body(history, strings.Replace(pair, "data", long, 1)+reminder), 16, 2048)
	require.Empty(t, reason)
	require.True(t, p.MatchesToolRetry(body(checkpoint, strings.Replace(pair, "data", pruned, 1))))
	require.False(t, p.MatchesToolRetry(body(checkpoint, strings.Replace(pair, "data", pruned+"!", 1))))
}

func TestDSHThinkingOnlyAssistantLooseFallback(t *testing.T) {
	const root = `{"model":"deepseek-flash","stream":true,"messages":[`
	const history = `{"role":"user","content":[{"type":"text","text":"start"}]},` +
		`{"role":"assistant","content":[{"type":"text","text":"ready"}]},` +
		`{"role":"user","content":[{"type":"text","text":"task"}]},` +
		`{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"},{"type":"tool_use","id":"a","name":"read","input":{}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"ok"}]},` +
		`{"role":"assistant","content":[{"type":"thinking","thinking":"truncated reasoning only"}]},` +
		`{"role":"user","content":[{"type":"text","text":"next"}]}]}`
	plan, reason := Analyze([]byte(root+history), 16, 2048)
	require.Empty(t, reason)
	require.NotNil(t, plan)
	require.Equal(t, "range", plan.Native)
}

func TestDSHLooseFailureReasonIsReported(t *testing.T) {
	const body = `{"model":"deepseek-flash","stream":true,"messages":[` +
		`{"role":"user","content":[{"type":"text","text":"start"}]},` +
		`{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"},{"type":"tool_use","id":"a","name":"read","input":{}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"<system-reminder>env</system-reminder>"}]}]},` +
		`{"role":"assistant","content":[{"type":"text","text":""}]},` +
		`{"role":"user","content":[{"type":"text","text":"next"}]}]}`
	plan, reason := Analyze([]byte(body), 16, 2048)
	require.Nil(t, plan)
	require.Equal(t, "unsafe", reason)
}

func TestDSHHistoricalImageUsesNativeFallback(t *testing.T) {
	const root = `{"model":"deepseek-flash","stream":true,"messages":[`
	messages := []string{
		`{"role":"user","content":[{"type":"text","text":"look"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"AA=="}}]}`,
		`{"role":"assistant","content":[{"type":"text","text":"ready"}]}`,
		`{"role":"user","content":[{"type":"text","text":"next"}]}`,
	}
	p, reason := Analyze([]byte(root+strings.Join(messages, ",")+`]}`), 16, 2048)
	require.Empty(t, reason)
	require.NotNil(t, p)
	require.Equal(t, "range", p.Native)
}

func TestDSHSystemMessageHistoryUsesNativeFallback(t *testing.T) {
	const root = `{"model":"deepseek-flash","stream":true,"messages":[`
	const system = `{"role":"system","content":[{"type":"text","text":"in-history system update"}]}`
	messages := []string{
		`{"role":"user","content":[{"type":"text","text":"start"}]}`,
		system,
		`{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"},{"type":"text","text":"reply"}]}`,
		system,
		`{"role":"user","content":[{"type":"text","text":"next"}]}`,
	}
	// The final filtered message is a user text, but an in-history system
	// message is present. It must fall back to DSH native compaction rather
	// than being reported as active_tool or an unsafe last message.
	p, reason := Analyze([]byte(root+strings.Join(messages, ",")+`]}`), 16, 2048)
	require.Empty(t, reason)
	require.NotNil(t, p)
	require.Equal(t, "range", p.Native)

	call := func(id string) string {
		return `{"role":"assistant","content":[{"type":"tool_use","id":"` + id + `","name":"read","input":{}}]}`
	}
	result := func(id string) string {
		return `{"role":"user","content":[{"type":"tool_result","tool_use_id":"` + id + `","content":[{"type":"text","text":"result"}]}]}`
	}
	messages = []string{
		`{"role":"user","content":[{"type":"text","text":"start"}]}`,
		system,
		call("t"),
		system,
		result("t"),
		system,
		call("u"),
		result("u"),
	}
	p, reason = Analyze([]byte(root+strings.Join(messages, ",")+`]}`), 16, 2048)
	require.Empty(t, reason)
	require.NotNil(t, p)
	require.Equal(t, "tool", p.Native)
	messages = append(messages, system)
	p, reason = Analyze([]byte(root+strings.Join(messages, ",")+`]}`), 16, 2048)
	require.Empty(t, reason)
	require.NotNil(t, p)
	require.Equal(t, "tool", p.Native)
}

func TestDSHNativeFallbackRequiresRecoverableHistory(t *testing.T) {
	const root = `{"model":"deepseek-flash","stream":true,"messages":[`
	const turn = `{"role":"user","content":[{"type":"text","text":"question"}]},{"role":"assistant","content":[{"type":"text","text":"answer"}]},`
	const prompt = `{"role":"user","content":[{"type":"text","text":"next"}]}]}`
	for _, tc := range []struct{ name, body, native, reason string }{
		{"budget", root + turn + turn + prompt, "budget", ""},
		{"one exchange", root + turn + prompt, "range", ""},
		{"no history", root + prompt, "", "short"},
		{"runtime", root + turn + turn + strings.Replace(prompt, `"next"}`, `"next"},{"type":"text","text":"<system-reminder>env</system-reminder>"}`, 1), "range", ""},
		{"only reminder", root + turn + strings.Replace(prompt, "next", "<system-reminder>env</system-reminder>", 1), "", "last"},
		{"nested checkpoint", root + turn + strings.Replace(prompt, "next", "<compacted-summary>", 1), "", "last"},
		{"incomplete call", root + strings.Replace(turn, `"type":"text","text":"answer"`, `"type":"tool_use","id":"x","name":"f","input":{}`, 1) + turn + prompt, "", "unsafe"},
		{"wrong model", strings.Replace(root, "deepseek-flash", "other", 1) + turn + prompt, "", "invalid"},
		{"wrong stream", strings.Replace(root, "true", `"true"`, 1) + turn + prompt, "", "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, reason := Analyze([]byte(tc.body), 16, 2048)
			require.Equal(t, tc.reason, reason)
			if reason != "" {
				require.Nil(t, p)
				return
			}
			require.Equal(t, tc.native, p.Native)
		})
	}
}

func TestDSHVersionOnlyReportsRelease(t *testing.T) {
	require.Equal(t, "version:0.2.0-rc.2", ClientVersion("deepseek-harness/0.2.0-rc.2 dsh-profile/desktop"))
	require.Equal(t, "version:1.2.3", ClientVersion("deepseek-harness/1.2.3+localname"))
	for _, ua := range []string{"deepseek-harness/unknown-user", "deepseek-harness/0.2.0-custom", "other/1.2.3", "deepseek-harness/1.0.1/other"} {
		require.Equal(t, "other", ClientVersion(ua))
	}
}
