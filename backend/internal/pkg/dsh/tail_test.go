package dsh

import (
	"encoding/json"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"strings"
	"testing"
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
