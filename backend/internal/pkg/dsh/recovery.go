package dsh

import (
	"strings"

	"github.com/tidwall/gjson"
)

func withoutReminders(blocks []gjson.Result) []gjson.Result {
	for len(blocks) > 0 {
		b := blocks[len(blocks)-1]
		text := b.Get("text").Str
		if b.Get("type").Str != "text" || len(b.Map()) != 2 ||
			!(strings.HasPrefix(text, "<system-reminder>") && strings.HasSuffix(strings.TrimSpace(text), "</system-reminder>") ||
				strings.HasPrefix(text, legacyRuntimeContext) ||
				strings.HasPrefix(text, clearedRuntimeContext)) {
			break
		}
		blocks = blocks[:len(blocks)-1]
	}
	return blocks
}

// 严格引用校验仍检查角色、工具 ID 和结果，并拒绝协议样文本与图片。
// 原生摘要降级使用 validatePairsLoose：结构仍严格校验，但不引用原文，
// 因此工具输出、合并的用户通知和历史图片等合法 DSH 数据可以交给 DSH 自己摘要。
func validatePairs(messages []gjson.Result) string {
	return validatePairsWith(messages, pairedResults, true)
}

func validatePairsLoose(messages []gjson.Result) string {
	return validatePairsWith(messages, pairedResultsLoose, false)
}

func validatePairsWith(messages []gjson.Result, pairs func(gjson.Result, gjson.Result, []gjson.Result) bool, strictAssistant bool) string {
	if len(messages)%2 == 0 {
		return "last"
	}
	for i := 0; i < len(messages); i += 2 {
		user := messages[i]
		if user.Get("role").Str != "user" || len(user.Map()) != 2 || !user.Get("content").IsArray() {
			return "invalid"
		}
		blocks := user.Get("content").Array()
		if len(blocks) == 0 {
			return "invalid"
		}
		if blocks[0].Get("type").Str == "tool_result" {
			if i == 0 || !pairs(messages[i-1], user, withoutReminders(blocks)) {
				return "active_tool"
			}
			continue
		}
		if i > 0 && !assistantBlocksMode(messages[i-1], nil, nil, strictAssistant) &&
			(strictAssistant || !assistantThinkingOnlyHistory(messages[i-1])) {
			return "unsafe"
		}
		for _, b := range blocks {
			if b.Get("type").Str != "text" || len(b.Map()) != 2 || b.Get("text").Type != gjson.String {
				if !strictAssistant && isImageBlock(b) {
					continue
				}
				return "unsafe"
			}
		}
	}
	return ""
}

func pairDigest(pair []gjson.Result) [32]byte {
	results := withoutReminders(pair[1].Get("content").Array())
	return dshPrefixDigest(append([]gjson.Result{pair[0]}, results...))
}

// toolResultBoundary reports whether every remaining block is a tool result.
// Any leading results plus trailing text/image blocks represent a merged user
// message; that continuation is not a pure tool boundary.
func toolResultBoundary(blocks []gjson.Result) bool {
	if len(blocks) == 0 || blocks[0].Get("type").Str != "tool_result" {
		return false
	}
	for _, b := range blocks {
		if b.Get("type").Str != "tool_result" {
			return false
		}
	}
	return true
}

// 2026-12-23 coder(lq): 工具边界的重试包含摘要、原调用、原结果三条消息。
// 只接受本次完整配对的原始或默认裁剪指纹；不能按某个相同的工具名/ID 计成功。
func (p *Plan) MatchesToolRetry(body []byte) bool {
	if p == nil || p.Native != "tool" || !gjson.ValidBytes(body) {
		return false
	}
	messages := nonSystemMessages(gjson.GetBytes(body, "messages").Array())
	if len(messages) != 3 || messages[0].Get("role").Str != "user" ||
		!strings.Contains(messages[0].Get("content.0.text").Str, "<compacted-summary>") {
		return false
	}
	blocks := messages[0].Get("content").Array()
	if len(blocks) < 2 || blocks[len(blocks)-1].Get("text").Str != "</compacted-summary>" ||
		!pairedResultsLoose(messages[1], messages[2], withoutReminders(messages[2].Get("content").Array())) {
		return false
	}
	digest := pairDigest(messages[1:])
	return digest == p.Last || digest == p.Pruned
}
