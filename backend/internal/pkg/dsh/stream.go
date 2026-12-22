package dsh

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
)

// 2026-12-22 coder(lq): 在合法 end_turn 前插入独立文本块。保留上游 usage、thinking
// 和 stop 事件；不能向拒答、截断、工具或空摘要中注入一段伪装成可用摘要的原文。
type Stream struct {
	Excerpt  string
	Injected bool
	Complete bool
	next     int
	text     bool
	invalid  bool
	open     string
}

const streamError = "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"api_error\",\"message\":\"Incomplete DSH checkpoint\"}}\n\n"

func (s *Stream) Line(line string) string {
	if s.Excerpt == "" {
		return line + "\n"
	}
	if strings.HasPrefix(line, "event:") {
		return ""
	}
	data, ok := strings.CutPrefix(line, "data:")
	if !ok {
		return line + "\n"
	}
	if s.invalid || s.Complete {
		return ""
	}
	if !gjson.Valid(data) {
		s.invalid = true
		return streamError
	}
	event := gjson.Parse(strings.TrimSpace(data))
	kind := event.Get("type").Str
	index := event.Get("index")
	validIndex := func(want int) bool {
		return index.Type == gjson.Number && index.Float() == float64(want)
	}
	switch kind {
	case "message_start", "ping":
	case "content_block_start":
		typ := event.Get("content_block.type").Str
		if s.Injected || s.open != "" || (typ != "text" && typ != "thinking") || !validIndex(s.next) {
			s.invalid = true
			return streamError
		}
		s.open = typ
		s.next++
		if typ == "text" && strings.TrimSpace(event.Get("content_block.text").Str) != "" {
			s.text = true
		}
	case "content_block_delta":
		// 2026-12-22 coder(lq): 错位的文本增量不能用作有效摘要，否则客户端可能只收到引用。
		delta := event.Get("delta.type").Str
		if s.open == "" || !validIndex(s.next-1) || (s.open == "text" && delta != "text_delta") ||
			(s.open == "thinking" && delta != "thinking_delta" && delta != "signature_delta") {
			s.invalid = true
			return streamError
		}
		if delta == "text_delta" && strings.TrimSpace(event.Get("delta.text").Str) != "" {
			s.text = true
		}
	case "content_block_stop":
		if s.open == "" || !validIndex(s.next-1) {
			s.invalid = true
			return streamError
		}
		s.open = ""
	case "message_delta":
		reason := event.Get("delta.stop_reason").Str
		if reason == "" {
			break
		}
		if reason != "end_turn" || !s.text || s.open != "" || s.Injected {
			s.invalid = true
			return streamError
		}
		s.Injected = true
		return s.block() + "event: message_delta\n" + line + "\n"
	case "message_stop":
		if !s.Injected {
			s.invalid = true
			return streamError
		}
		s.Complete = true
	case "error":
		s.invalid = true
	default:
		s.invalid = true
		return streamError
	}
	return "event: " + kind + "\n" + line + "\n"
}

func (s *Stream) block() string {
	var b strings.Builder
	fmt.Fprintf(&b, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":%d,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n", s.next)
	// 2026-12-22 coder(lq): 按 UTF-8 边界分帧，避免客户端或代理的单行长度上限。
	text := "\n\n" + s.Excerpt
	for len(text) > 0 {
		n := min(8192, len(text))
		for n < len(text) && text[n]&0xc0 == 0x80 {
			n--
		}
		part, _ := json.Marshal(text[:n])
		fmt.Fprintf(&b, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":%d,\"delta\":{\"type\":\"text_delta\",\"text\":%s}}\n\n", s.next, part)
		text = text[n:]
	}
	fmt.Fprintf(&b, "event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":%d}\n\n", s.next)
	return b.String()
}
