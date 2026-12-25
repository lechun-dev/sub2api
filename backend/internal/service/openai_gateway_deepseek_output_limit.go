package service

import (
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// clampAnthropicMaxTokens only lowers an existing Anthropic request max_tokens.
// The DeepSeek group value is an output ceiling, not a new default: requests
// already below it keep their original value. A thinking budget that is not
// below the ceiling would make the request invalid, so those requests are left
// untouched rather than rewriting multiple fields.
func clampAnthropicMaxTokens(body []byte, cap int) []byte {
	if cap <= 0 || !gjson.ValidBytes(body) {
		return body
	}
	maxTokens := gjson.GetBytes(body, "max_tokens")
	if maxTokens.Type != gjson.Number || maxTokens.Int() <= int64(cap) {
		return body
	}
	if budget := gjson.GetBytes(body, "thinking.budget_tokens"); budget.Exists() && budget.Int() >= int64(cap) {
		return body
	}
	out, err := sjson.SetBytes(body, "max_tokens", cap)
	if err != nil {
		return body
	}
	return out
}
