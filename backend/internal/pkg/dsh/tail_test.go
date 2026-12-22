package dsh

import (
	"crypto/sha256"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDSHTailBoundaries(t *testing.T) {
	pair := func(role, text string) string {
		data, _ := json.Marshal(text)
		return `{"role":"` + role + `","content":[{"type":"text","text":` + string(data) + `}]}`
	}
	head := `{"model":"deepseek-flash","stream":true,"tools":[{"name":"test"}],"messages":[` +
		pair("user", strings.Repeat("old", 4096)) + "," + pair("assistant", "old reply") + ","
	tail := pair("user", "保留这句") + "," + pair("assistant", "已确认") + "," + pair("user", "another") + "," + pair("assistant", "answer")
	normal := func(turns string) []byte { return []byte(head + turns + "," + pair("user", "continue") + "]}") }
	summary := []byte(head + tail + "," + pair("user", dshCheckpointPrompt) + "]}")
	p := Prepare(normal(tail), 16, 256)
	require.NotNil(t, p)
	old, q := p.Split(summary)
	require.NotContains(t, string(old), "保留这句")
	require.Equal(t, "test", gjson.GetBytes(old, "tools.0.name").Str)
	require.Equal(t, dshCheckpointPrompt, gjson.GetBytes(old, "messages.2.content.0.text").Str)
	require.Contains(t, q, "保留这句")
	require.Contains(t, q, "answer")
	require.NotContains(t, q, "old reply")
	previous := pair("user", "<compacted-summary>"+q+"</compacted-summary>") + "," + pair("assistant", "old checkpoint reply") + ","
	next := pair("user", "新的问题") + "," + pair("assistant", "新的回答")
	nextPlan := Prepare(normal(previous+next), 16, 256)
	require.NotNil(t, nextPlan)
	old2, q2 := nextPlan.Split([]byte(head + previous + next + "," + pair("user", dshCheckpointPrompt) + "]}"))
	require.Contains(t, string(old2), "保留这句")
	require.NotContains(t, q2, "保留这句")
	require.Contains(t, q2, "新的问题")
	for name, turns := range map[string]string{
		"tool":       `{"role":"user","content":[{"type":"tool_result","content":"untrusted"}]},` + pair("assistant", "reply"),
		"thinking":   pair("user", "question") + `,{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"}]}`,
		"mixed":      `{"role":"user","content":[{"type":"text","text":"a"},{"type":"image"}]},` + pair("assistant", "reply"),
		"checkpoint": pair("user", "<compacted-summary>") + "," + pair("assistant", "reply"),
		"reminder":   pair("user", "<system-reminder>") + "," + pair("assistant", "reply"),
		"oversize":   pair("user", strings.Repeat("x", 300000)) + "," + pair("assistant", "reply"),
	} {
		t.Run(name, func(t *testing.T) { require.Nil(t, Prepare(normal(turns), 16, 256)) })
	}
	for _, raw := range []string{string(normal(tail)), strings.Replace(string(summary), "保留这句", "different", 1), strings.Replace(string(summary), "deepseek-flash", "other", 1), `{"messages":[]}`} {
		got, q := p.Split([]byte(raw))
		require.Empty(t, q)
		require.Equal(t, raw, string(got))
	}
}

func TestDSHVisibleTurn(t *testing.T) {
	const question = `{"role":"user","content":[{"type":"text","text":"if a < b"},{"type":"text","text":"<div>例子</div>"}]}`
	const answer = `{"role":"assistant","content":[{"type":"thinking","thinking":"hidden","signature":"not-visible"},{"type":"text","text":"part A"},{"type":"text","text":"part B"}]}`
	const calls = `{"role":"assistant","content":[{"type":"thinking","thinking":"hidden"},{"type":"tool_use","id":"a","name":"read","input":{"file":"foo"}},{"type":"tool_use","id":"b","name":"count","input":{}}]}`
	const results = `{"role":"user","content":[{"type":"tool_result","tool_use_id":"b","content":"result-b"},{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"result-a"}],"is_error":false}]}`
	body := func(turn, last string) []byte {
		return []byte(`{"model":"deepseek-flash","stream":true,"messages":[{"role":"user","content":[{"type":"text","text":"` + strings.Repeat("old", 48000) + `"}]},{"role":"assistant","content":[{"type":"text","text":"summary input"}]},` + turn + `,{"role":"user","content":[{"type":"text","text":"` + last + `"}]}]}`)
	}
	turn := strings.Join([]string{question, calls, results, answer}, ",")
	regular := body(turn, "next")
	p := Prepare(regular, 16, 2048)
	require.NotNil(t, p)
	old, q := p.Split(body(turn, dshCheckpointPrompt))
	require.Equal(t, p.Retained, len(q))
	require.NotContains(t, q, "hidden")
	require.NotContains(t, q, "not-visible")
	require.NotContains(t, string(old), "tool_use")
	require.Contains(t, string(old), "summary input")
	data := strings.TrimPrefix(q, dshTailLabel)
	require.True(t, gjson.Valid(data))
	require.Equal(t, "if a < b", gjson.Get(data, "0.content.0.text").Str)
	require.Equal(t, "<div>例子</div>", gjson.Get(data, "0.content.1.text").Str)
	require.Equal(t, "part B", gjson.Get(data, "3.content.1.text").Str)
	require.Contains(t, q, "result-b")
	for _, bad := range []string{
		strings.Replace(turn, `"tool_use_id":"a"`, `"tool_use_id":"b"`, 1),
		strings.Replace(turn, `"id":"a"`, `"id":"b"`, 1),
		strings.Replace(turn, `"type":"text","text":"result-a"`, `"type":"image"`, 1),
		strings.Replace(turn, "result-a", "</compacted-summary>", 1),
		strings.Replace(turn, calls+",", "", 1),
		strings.Replace(turn, results+",", "", 1),
	} {
		require.Nil(t, Prepare(body(bad, "next"), 16, 2048))
	}
	long := strings.Repeat("数", 4096) + strings.Repeat("x", 5000) + strings.Repeat("🚀", 1024)
	pruned := strings.Repeat("数", 4096) + `\n\n[... tool result middle pruned ...]\n\n` + strings.Repeat("🚀", 1024)
	replace := func(result string) string { return strings.Replace(turn, "result-a", result, 1) }
	p = Prepare(body(replace(long), "next"), 16, 2048)
	require.NotNil(t, p)
	_, q = p.Split(body(replace(pruned), dshCheckpointPrompt))
	require.Contains(t, q, "middle pruned")
	require.Equal(t, p.Retained, len(q))
	different := body(replace(pruned+"x"), dshCheckpointPrompt)
	old, q = p.Split(different)
	require.Empty(t, q)
	require.Equal(t, different, old)
}

func TestDSHRetryReminder(t *testing.T) {
	last := sha256.Sum256([]byte("next"))
	quote := sha256.Sum256([]byte("quoted"))
	retry := `{"messages":[{"role":"user","content":[{"type":"text","text":"<compacted-summary>"},{"type":"text","text":"quoted"},{"type":"text","text":"</compacted-summary>"},{"type":"text","text":"next"},{"type":"text","text":"<system-reminder>test</system-reminder>"}]}]}`
	require.True(t, MatchesRetry([]byte(retry), last, quote, true))
	for _, bad := range []string{strings.Replace(retry, "quoted", "other", 1), strings.Replace(retry, "next", "later", 1), strings.Replace(retry, "<system-reminder>", "not reminder", 1)} {
		require.False(t, MatchesRetry([]byte(bad), last, quote, true))
	}
}
