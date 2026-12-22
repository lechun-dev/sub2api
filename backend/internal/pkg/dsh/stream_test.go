package dsh

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestDSHStream(t *testing.T) {
	const start = `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`
	const text = `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"summary"}}`
	const stop = `data: {"type":"content_block_stop","index":0}`
	const end = `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":42}}`
	const done = `data: {"type":"message_stop"}`
	quote := strings.Repeat("近期原文", 8000)
	stream := Stream{Excerpt: quote}
	for _, line := range []string{start, text, stop} {
		stream.Line(line)
	}
	data := stream.Line(end)
	require.Contains(t, data, end)
	var recovered strings.Builder
	for _, line := range strings.Split(data, "\n") {
		if strings.HasPrefix(line, "data: ") {
			recovered.WriteString(gjson.Get(line[6:], "delta.text").Str)
		}
	}
	require.Equal(t, "\n\n"+quote, recovered.String())
	require.False(t, stream.Complete)
	stream.Line(done)
	require.True(t, stream.Complete)
	for name, lines := range map[string][]string{
		"truncated":  {start, text, stop, strings.Replace(end, "end_turn", "max_tokens", 1), done},
		"refused":    {start, text, stop, strings.Replace(end, "end_turn", "refusal", 1), done},
		"incomplete": {start, text, done},
		"empty":      {start, stop, end, done},
		"orphan":     {text, end, done},
		"wrongIndex": {start, strings.Replace(text, "0", "1", 1), stop, end, done},
		"malformed":  {start, text, stop, end[:len(end)-1], done},
		"wrongType":  {strings.Replace(start, "text", "thinking", 1), text, stop, end, done},
		"tool":       {strings.Replace(start, "text", "tool_use", 1), text, stop, end, done},
		"error":      {start, text, `data: {"type":"error"}`, stop, end, done},
	} {
		t.Run(name, func(t *testing.T) {
			bad := Stream{Excerpt: quote}
			errors := 0
			for _, line := range lines {
				output := bad.Line(line)
				require.NotContains(t, output, "近期原文")
				errors += strings.Count(output, "event: error")
			}
			require.Equal(t, 1, errors)
			require.False(t, bad.Complete)
		})
	}
}
