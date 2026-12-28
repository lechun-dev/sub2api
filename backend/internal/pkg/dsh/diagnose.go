package dsh

import "github.com/tidwall/gjson"

// ExplainActiveTool returns a bounded, content-free code describing why the
// loose pair validator would still report active_tool. It is diagnostic only;
// it must not be used to decide whether a request is safe.
func ExplainActiveTool(body []byte) string {
	if !gjson.ValidBytes(body) {
		return "invalid_json"
	}
	messages := nonSystemMessages(gjson.GetBytes(body, "messages").Array())
	if len(messages) == 0 {
		return "empty_messages"
	}
	if len(messages)%2 == 0 {
		return "even_messages"
	}
	for i := 0; i < len(messages); i += 2 {
		msg := messages[i]
		if msg.Get("role").Str != "user" || len(msg.Map()) != 2 || !msg.Get("content").IsArray() {
			return "user_message_shape"
		}
		blocks := msg.Get("content").Array()
		if len(blocks) == 0 {
			return "empty_user_content"
		}
		if blocks[0].Get("type").Str != "tool_result" {
			continue
		}
		if i == 0 {
			return "orphan_tool_result"
		}
		if detail := pairedResultsLooseDetail(messages[i-1], msg, withoutReminders(blocks)); detail != "" {
			return detail
		}
	}
	return ""
}

// ExplainLoose returns a bounded, content-free code for the first failure of
// the loose native-fallback validator. Diagnostic only.
func ExplainLoose(body []byte) string {
	if !gjson.ValidBytes(body) {
		return "invalid_json"
	}
	messages := nonSystemMessages(gjson.GetBytes(body, "messages").Array())
	if len(messages) == 0 {
		return "empty_messages"
	}
	if len(messages)%2 == 0 {
		return "even_messages"
	}
	for i := 0; i < len(messages); i += 2 {
		msg := messages[i]
		if msg.Get("role").Str != "user" || len(msg.Map()) != 2 || !msg.Get("content").IsArray() {
			return "user_message_shape"
		}
		blocks := msg.Get("content").Array()
		if len(blocks) == 0 {
			return "empty_user_content"
		}
		if blocks[0].Get("type").Str == "tool_result" {
			if i == 0 {
				return "orphan_tool_result"
			}
			if detail := pairedResultsLooseDetail(messages[i-1], msg, withoutReminders(blocks)); detail != "" {
				return detail
			}
			continue
		}
		if i > 0 && !assistantBlocksMode(messages[i-1], nil, nil, false) {
			if assistantThinkingOnlyHistory(messages[i-1]) {
				return "assistant_thinking_only"
			}
			if detail := assistantValidationDetail(messages[i-1], map[string]bool{}); detail != "" {
				return detail
			}
			return "assistant_invalid"
		}
		for _, b := range blocks {
			if b.Get("type").Str == "text" && len(b.Map()) == 2 && b.Get("text").Type == gjson.String {
				continue
			}
			if isImageBlock(b) {
				continue
			}
			if b.Get("type").Str == "text" {
				return "user_text_shape"
			}
			if b.Get("type").Str == "image" {
				return "user_image_shape"
			}
			return "user_block_other"
		}
	}
	return ""
}

func pairedResultsLooseDetail(assistant, result gjson.Result, blocks []gjson.Result) string {
	pending := map[string]bool{}
	if !assistantBlocksMode(assistant, pending, nil, false) {
		if detail := assistantValidationDetail(assistant, map[string]bool{}); detail != "" {
			return detail
		}
		return "assistant_invalid"
	}
	if result.Get("role").Str != "user" || len(result.Map()) != 2 || !result.Get("content").IsArray() {
		return "result_message_shape"
	}
	sawToolResult := false
	sawTrailing := false
	for _, b := range blocks {
		switch b.Get("type").Str {
		case "text":
			if !sawToolResult {
				return "text_before_result"
			}
			if !isTextBlock(b) {
				return "trailing_text_shape"
			}
			sawTrailing = true
		case "image":
			if !sawToolResult {
				return "image_before_result"
			}
			if !isImageBlock(b) {
				return "trailing_image_shape"
			}
			sawTrailing = true
		case "tool_result":
			if sawTrailing {
				return "result_after_trailing"
			}
			id := b.Get("tool_use_id").Str
			if !pending[id] {
				return "result_id_not_pending"
			}
			delete(pending, id)
			fields := len(b.Map())
			if v := b.Get("is_error"); v.Exists() {
				if v.Type != gjson.True && v.Type != gjson.False {
					return "result_is_error_type"
				}
				fields--
			}
			if fields != 3 {
				return "result_fields"
			}
			content := b.Get("content")
			if content.IsArray() {
				for _, part := range content.Array() {
					if !isTextBlock(part) && !isImageBlock(part) {
						return "result_part_other"
					}
				}
			} else if content.Type != gjson.String {
				return "result_content_type"
			}
			sawToolResult = true
		default:
			return "result_block_other"
		}
	}
	if len(pending) > 0 {
		return "pending_tool_calls"
	}
	return ""
}

func assistantValidationDetail(m gjson.Result, calls map[string]bool) string {
	if m.Get("role").Str != "assistant" || len(m.Map()) != 2 || !m.Get("content").IsArray() {
		return "assistant_shape"
	}
	hasText := false
	for _, b := range m.Get("content").Array() {
		switch b.Get("type").Str {
		case "thinking", "redacted_thinking":
			continue
		case "text":
			if !isTextBlock(b) {
				return "assistant_text_shape"
			}
			hasText = hasText || len(b.Get("text").Str) > 0
		case "tool_use":
			if b.Get("id").Str == "" {
				return "assistant_tool_id_empty"
			}
			if calls[b.Get("id").Str] {
				return "assistant_tool_id_duplicate"
			}
			if b.Get("name").Str == "" {
				return "assistant_tool_name_empty"
			}
			if !b.Get("input").IsObject() {
				return "assistant_tool_input_shape"
			}
			if len(b.Map()) != 4 {
				return "assistant_tool_fields"
			}
			calls[b.Get("id").Str] = true
		default:
			return "assistant_block_other"
		}
	}
	if calls != nil && len(calls) == 0 {
		return "assistant_no_tool_use"
	}
	if calls == nil && !hasText {
		return "assistant_no_text"
	}
	return "assistant_invalid"
}
