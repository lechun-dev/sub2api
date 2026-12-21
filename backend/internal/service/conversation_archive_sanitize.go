package service

import (
	"regexp"
	"strings"
)

// 这些块由 Agent/客户端框架注入，不属于用户原话，归档前统一剥离。
var conversationArchiveAgentContextPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?is)<system-reminder\b[^>]*>.*?</system-reminder>`),
	regexp.MustCompile(`(?is)<environment_context\b[^>]*>.*?</environment_context>`),
}

func stripConversationArchiveAgentContext(content string) string {
	for _, pattern := range conversationArchiveAgentContextPatterns {
		content = pattern.ReplaceAllString(content, "")
	}
	return strings.TrimSpace(content)
}

func sanitizeConversationArchiveUserMessages(messages []ConversationArchiveMessage) []ConversationArchiveMessage {
	cleaned := make([]ConversationArchiveMessage, len(messages))
	copy(cleaned, messages)
	for i := range cleaned {
		if cleaned[i].Role == "user" {
			cleaned[i].Content = stripConversationArchiveAgentContext(cleaned[i].Content)
		}
	}
	return cleaned
}

// NormalizeConversationArchiveMessages 剥离用户消息里的 Agent 上下文，并只保留
// 最后一条仍有内容的用户消息；历史和工具/system/assistant 消息不会进入最终归档。
func NormalizeConversationArchiveMessages(messages []ConversationArchiveMessage) []ConversationArchiveMessage {
	return currentTurnUserMessages(sanitizeConversationArchiveUserMessages(messages))
}
