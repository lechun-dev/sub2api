package dsh

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// 2026-12-22 coder(lq): 普通代码里的 < 不是边界。只拒绝协议控制标记；序列化引用时
// 保持 JSON 的 HTML 转义，历史里的标签不能闭合外层 checkpoint。
func visibleText(b gjson.Result) bool {
	if !isTextBlock(b) {
		return false
	}
	s := b.Get("text").Str
	for _, marker := range []string{"<compacted-summary", "</compacted-summary", "<system-reminder", "</system-reminder", dshTailLabel, dshCheckpointPrompt, legacyCheckpointPrompt, legacyRuntimeContext} {
		if strings.Contains(s, marker) {
			return false
		}
	}
	return true
}

// isTextBlock is the structural text-block check used for tool output data.
// Tool results may legitimately contain protocol-looking strings (for example
// when reading source or documentation). They are not control messages and
// are JSON-escaped when quoted, so marker strings must not invalidate a tool
// pair and permanently block the whole session from compaction.
func isTextBlock(b gjson.Result) bool {
	return b.Get("type").Str == "text" && len(b.Map()) == 2 && b.Get("text").Type == gjson.String
}

func isImageBlock(b gjson.Result) bool {
	if b.Get("type").Str != "image" {
		return false
	}
	if source := b.Get("source"); source.IsObject() {
		switch source.Get("type").Str {
		case "base64":
			return source.Get("media_type").Type == gjson.String && source.Get("data").Type == gjson.String
		case "file":
			return source.Get("file_id").Type == gjson.String
		}
	}
	// An un-serialized DSH surface attachment is also a valid image marker.
	return b.Get("attachment.attachmentId").Type == gjson.String
}

func userText(m gjson.Result) bool {
	if m.Get("role").Str != "user" || !m.Get("content").IsArray() || len(m.Map()) != 2 {
		return false
	}
	return userBlocks(m.Get("content").Array())
}

func userBlocks(blocks []gjson.Result) bool {
	hasText := false
	for _, b := range blocks {
		if !visibleText(b) {
			return false
		}
		hasText = hasText || strings.TrimSpace(b.Get("text").Str) != ""
	}
	return hasText
}

// 2026-12-22 coder(lq): 从完整回答向前回溯到发起问题。每一步必须是相邻的
// assistant(tool_use...) / user(tool_result...)，包括并行调用；不跨越未完成的工具轮。
func turnStart(m []gjson.Result, end int) int {
	if end < 2 || !assistantBlocks(m[end-1], nil, nil) {
		return -1
	}
	for i := end - 2; i >= 0; i -= 2 {
		if userText(m[i]) {
			return i
		}
		if i < 1 || !toolPair(m[i-1], m[i]) {
			break
		}
	}
	return -1
}

func assistantBlocks(m gjson.Result, calls map[string]bool, out *[]json.RawMessage) bool {
	return assistantBlocksMode(m, calls, out, true)
}

func assistantBlocksMode(m gjson.Result, calls map[string]bool, out *[]json.RawMessage, strictText bool) bool {
	if m.Get("role").Str != "assistant" || len(m.Map()) != 2 || !m.Get("content").IsArray() {
		return false
	}
	hasText := false
	for _, b := range m.Get("content").Array() {
		switch b.Get("type").Str {
		case "thinking", "redacted_thinking":
			continue
		case "text":
			if strictText {
				if !visibleText(b) {
					return false
				}
			} else if !isTextBlock(b) {
				return false
			}
			hasText = hasText || strings.TrimSpace(b.Get("text").Str) != ""
		case "tool_use":
			id := b.Get("id").Str
			if calls == nil || id == "" || calls[id] || b.Get("name").Str == "" || !b.Get("input").IsObject() || len(b.Map()) != 4 {
				return false
			}
			calls[id] = true
		default:
			return false
		}
		if out != nil {
			*out = append(*out, json.RawMessage(b.Raw))
		}
	}
	if calls != nil {
		return len(calls) > 0
	}
	return hasText
}

// assistantThinkingOnlyHistory recognizes a DSH assistant step that ended
// after reasoning without a visible text or tool-call block (for example when
// the provider stopped at max_tokens during thinking). Loose native fallback
// may accept it as preceding history because it never quotes this message.
func assistantThinkingOnlyHistory(m gjson.Result) bool {
	if m.Get("role").Str != "assistant" || len(m.Map()) != 2 || !m.Get("content").IsArray() {
		return false
	}
	blocks := m.Get("content").Array()
	if len(blocks) == 0 {
		return false
	}
	for _, b := range blocks {
		switch b.Get("type").Str {
		case "thinking", "redacted_thinking":
		default:
			return false
		}
	}
	return true
}

func toolPair(assistant, result gjson.Result) bool {
	return pairedResults(assistant, result, result.Get("content").Array())
}

func pairedResults(assistant, result gjson.Result, blocks []gjson.Result) bool {
	return pairedResultsMode(assistant, result, blocks, true)
}

// pairedResultsLoose still enforces exact tool IDs and result shape, but
// accepts valid text/image blocks and protocol-looking text in data blocks.
// Native fallback never quotes the result, so those strings are inert data.
func pairedResultsLoose(assistant, result gjson.Result, blocks []gjson.Result) bool {
	return pairedResultsMode(assistant, result, blocks, false)
}

func pairedResultsMode(assistant, result gjson.Result, blocks []gjson.Result, strictText bool) bool {
	pending := map[string]bool{}
	if !assistantBlocksMode(assistant, pending, nil, strictText) || result.Get("role").Str != "user" ||
		len(result.Map()) != 2 || !result.Get("content").IsArray() {
		return false
	}
	sawToolResult := false
	sawTrailingText := false
	for _, b := range blocks {
		if b.Get("type").Str == "text" {
			// DSH's serializer merges a user message injected after a tool result
			// (for example a background-job completion notice) into that same
			// user content array. Such text is valid only after the result
			// blocks and only in loose/native validation; it is never quoted.
			if strictText || !sawToolResult || !isTextBlock(b) {
				return false
			}
			sawTrailingText = true
			continue
		}
		if !strictText && sawToolResult && isImageBlock(b) {
			sawTrailingText = true
			continue
		}
		if sawTrailingText {
			return false
		}
		id := b.Get("tool_use_id").Str
		if b.Get("type").Str != "tool_result" || !pending[id] {
			return false
		}
		sawToolResult = true
		delete(pending, id)
		fields := len(b.Map())
		if v := b.Get("is_error"); v.Exists() {
			if v.Type != gjson.True && v.Type != gjson.False {
				return false
			}
			fields--
		}
		if fields != 3 {
			return false
		}
		content := b.Get("content")
		if content.IsArray() {
			for _, part := range content.Array() {
				if strictText {
					if !visibleText(part) {
						return false
					}
				} else if !isTextBlock(part) && !isImageBlock(part) {
					return false
				}
			}
		} else if content.Type != gjson.String {
			return false
		}
	}
	return len(pending) == 0
}

// 2026-12-22 coder(lq): 只把可见块编码为被引用的数据，不把思考、签名或工具调用
// 恢复为可执行的消息。预算按实际 JSON 长度计算，而非原消息（可能包含大量 thinking）。
func quoteTurn(m []gjson.Result, remaining int) ([]byte, error) {
	type message struct {
		Role    string            `json:"role"`
		Content []json.RawMessage `json:"content"`
	}
	turn := make([]message, len(m))
	for i, item := range m {
		turn[i].Role = item.Get("role").Str
		if i%2 == 0 {
			for _, b := range item.Get("content").Array() {
				turn[i].Content = append(turn[i].Content, json.RawMessage(b.Raw))
			}
		} else {
			var calls map[string]bool
			if i != len(m)-1 {
				calls = map[string]bool{}
			}
			if !assistantBlocks(item, calls, &turn[i].Content) {
				return nil, errUnsafe
			}
		}
		for _, block := range turn[i].Content {
			remaining -= len(block)
			if remaining < 0 {
				return nil, errBudget
			}
		}
	}
	data, err := json.Marshal(turn)
	if err != nil {
		return nil, err
	}
	return data[1 : len(data)-1], nil
}

// 2026-12-22 coder(lq): 已验证版本的 overflow 会先按 Unicode 码点裁剪长工具输出。
// 只额外接受默认裁剪器产生的精确指纹，不按工具 ID 猜测历史一致，也不持久化正文。
func prunedHistory(m []gjson.Result) []gjson.Result {
	var changed []gjson.Result
	for i, item := range m {
		if item.Get("role").Str != "user" || len(item.Raw) < 8192 || !strings.Contains(item.Raw, "tool_result") {
			continue
		}
		raw := item.Raw
		for j, block := range item.Get("content").Array() {
			if block.Get("type").Str != "tool_result" || !block.Get("content").IsArray() {
				continue
			}
			content, err := pruneToolText(block.Get("content").Array())
			if err != nil {
				return nil
			}
			if content == "" {
				continue
			}
			raw, err = sjson.SetRaw(raw, fmt.Sprintf("content.%d.content", j), content)
			if err != nil {
				return nil
			}
		}
		if raw != item.Raw {
			if changed == nil {
				changed = append([]gjson.Result(nil), m...)
			}
			changed[i] = gjson.Parse(raw)
		}
	}
	return changed
}

// 2026-12-22 coder(lq): 与 DSH 默认裁剪器一致，在所有文本块之间共用首尾预算；
// 大段被丢弃的工具内容不转成 []rune，避免超大请求瞬间分配数倍内存。
func pruneToolText(parts []gjson.Result) (string, error) {
	const threshold, keepHead, keepTail = 8192, 4096, 1024
	total := 0
	for _, part := range parts {
		if part.Get("type").Str == "text" {
			total += utf8.RuneCountInString(part.Get("text").Str)
		}
	}
	if total <= threshold {
		return "", nil
	}
	kept := make([]json.RawMessage, 0, len(parts))
	offset, marked := 0, false
	for _, part := range parts {
		if part.Get("type").Str != "text" {
			kept = append(kept, json.RawMessage(part.Raw))
			continue
		}
		text := part.Get("text").Str
		var value strings.Builder
		for _, r := range text {
			if offset < keepHead || offset >= total-keepTail {
				value.WriteRune(r)
			} else if !marked {
				value.WriteString("\n\n[... tool result middle pruned ...]\n\n")
				marked = true
			}
			offset++
		}
		if value.Len() == 0 {
			continue
		}
		encoded, err := wireJSON(value.String())
		if err != nil {
			return "", err
		}
		raw, err := sjson.SetRaw(part.Raw, "text", encoded)
		if err != nil {
			return "", err
		}
		kept = append(kept, json.RawMessage(raw))
	}
	return wireJSON(kept)
}

func wireJSON(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSpace(buf.String()), nil
}
