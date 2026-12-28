package dsh

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestExplainActiveTool(t *testing.T) {
	const head = `{"messages":[{"role":"user","content":[{"type":"text","text":"start"}]},{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"read","input":{}}]},`
	const valid = head + `{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"ok"}]}]}`
	require.Empty(t, ExplainActiveTool([]byte(valid)))

	missingID := head + `{"role":"user","content":[{"type":"tool_result","tool_use_id":"b","content":"ok"}]}]}`
	require.Equal(t, "result_id_not_pending", ExplainActiveTool([]byte(missingID)))

	resultFields := head + `{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":"ok","cache_control":{}}]}]}`
	require.Equal(t, "result_fields", ExplainActiveTool([]byte(resultFields)))
}

func TestExplainLoose(t *testing.T) {
	const body = `{"messages":[{"role":"user","content":[{"type":"text","text":"q"}]},` +
		`{"role":"assistant","content":[{"type":"text","text":""}]},` +
		`{"role":"user","content":[{"type":"text","text":"next"}]}]}`
	require.NotEmpty(t, ExplainLoose([]byte(body)))
}
