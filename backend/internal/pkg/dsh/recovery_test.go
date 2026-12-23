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
	returned, q := plan.Split(retry)
	require.Same(t, &retry[0], &returned[0])
	require.Empty(t, q)
	for name, bad := range map[string]string{
		"missing":        strings.Replace(pair, `{"type":"tool_result","tool_use_id":"b","content":"out"},`, "", 1),
		"duplicate":      strings.Replace(pair, `"tool_use_id":"a"`, `"tool_use_id":"b"`, 1),
		"wrong":          strings.Replace(pair, `"tool_use_id":"a"`, `"tool_use_id":"c"`, 1),
		"image":          strings.Replace(pair, `"type":"text","text":"data"`, `"type":"image"`, 1),
		"duplicate call": strings.Replace(pair, `"id":"a"`, `"id":"b"`, 1),
		"extra text":     pair + `,{"type":"text","text":"not a reminder"}`,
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
