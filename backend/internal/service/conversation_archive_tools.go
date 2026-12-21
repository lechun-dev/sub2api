package service

import (
	"bytes"
	"encoding/json"
	"strings"
)

// conversationResponseHasToolCalls 判断客户端收到的响应是否是工具调用轮次。
// 这类响应是中间结果，即使同时带了可见文字，也不应作为用户会话落库。
func conversationResponseHasToolCalls(protocol string, stream bool, body []byte) bool {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return false
	}
	if stream || bytes.HasPrefix(body, []byte("event:")) || bytes.HasPrefix(body, []byte("data:")) {
		return conversationSSEHasToolCalls(protocol, body)
	}
	if body[0] != '{' {
		return false
	}
	switch protocol {
	case ConversationArchiveProtocolAnthropicMessages:
		return conversationAnthropicResponseHasToolCalls(body)
	case ConversationArchiveProtocolOpenAIChat:
		return conversationChatResponseHasToolCalls(body)
	case ConversationArchiveProtocolOpenAIResponses:
		return conversationResponsesResponseHasToolCalls(body)
	case ConversationArchiveProtocolGemini:
		return conversationGeminiResponseHasToolCalls(body)
	default:
		return false
	}
}

func conversationAnthropicResponseHasToolCalls(body []byte) bool {
	var response struct {
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type string `json:"type"`
		} `json:"content"`
	}
	if json.Unmarshal(body, &response) != nil {
		return false
	}
	if conversationAnthropicStopReasonIsTool(response.StopReason) {
		return true
	}
	for _, block := range response.Content {
		if conversationAnthropicToolBlockType(block.Type) {
			return true
		}
	}
	return false
}

func conversationChatResponseHasToolCalls(body []byte) bool {
	var response struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				ToolCalls    json.RawMessage `json:"tool_calls"`
				FunctionCall json.RawMessage `json:"function_call"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(body, &response) != nil || len(response.Choices) == 0 {
		return false
	}
	choice := response.Choices[0]
	return conversationChatFinishReasonIsTool(choice.FinishReason) ||
		conversationJSONValuePresent(choice.Message.ToolCalls) ||
		conversationJSONValuePresent(choice.Message.FunctionCall)
}

func conversationResponsesResponseHasToolCalls(body []byte) bool {
	var response struct {
		Status string `json:"status"`
		Output []struct {
			Type string `json:"type"`
		} `json:"output"`
	}
	if json.Unmarshal(body, &response) != nil {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(response.Status), "requires_action") {
		return true
	}
	for _, item := range response.Output {
		if conversationResponsesOutputTypeIsTool(item.Type) {
			return true
		}
	}
	return false
}

func conversationGeminiResponseHasToolCalls(body []byte) bool {
	var response struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					FunctionCall      json.RawMessage `json:"functionCall"`
					FunctionCallSnake json.RawMessage `json:"function_call"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if json.Unmarshal(body, &response) != nil || len(response.Candidates) == 0 {
		return false
	}
	for _, part := range response.Candidates[0].Content.Parts {
		if conversationJSONValuePresent(part.FunctionCall) ||
			conversationJSONValuePresent(part.FunctionCallSnake) {
			return true
		}
	}
	return false
}

func conversationSSEHasToolCalls(protocol string, body []byte) bool {
	for _, rawLine := range bytes.Split(body, []byte("\n")) {
		line := strings.TrimSpace(string(rawLine))
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" || payload == "[DONE]" {
			continue
		}
		if conversationStreamEventHasToolCalls(protocol, []byte(payload)) {
			return true
		}
	}
	return false
}

func conversationStreamEventHasToolCalls(protocol string, payload []byte) bool {
	switch protocol {
	case ConversationArchiveProtocolAnthropicMessages:
		var event struct {
			Type         string `json:"type"`
			ContentBlock struct {
				Type string `json:"type"`
			} `json:"content_block"`
			Delta struct {
				Type       string `json:"type"`
				StopReason string `json:"stop_reason"`
			} `json:"delta"`
		}
		if json.Unmarshal(payload, &event) != nil {
			return false
		}
		if strings.EqualFold(strings.TrimSpace(event.Type), "content_block_start") &&
			conversationAnthropicToolBlockType(event.ContentBlock.Type) {
			return true
		}
		if strings.EqualFold(strings.TrimSpace(event.Delta.Type), "input_json_delta") {
			return true
		}
		return conversationAnthropicStopReasonIsTool(event.Delta.StopReason)
	case ConversationArchiveProtocolOpenAIChat:
		var chunk struct {
			Choices []struct {
				FinishReason string `json:"finish_reason"`
				Delta        struct {
					ToolCalls    json.RawMessage `json:"tool_calls"`
					FunctionCall json.RawMessage `json:"function_call"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal(payload, &chunk) != nil || len(chunk.Choices) == 0 {
			return false
		}
		choice := chunk.Choices[0]
		return conversationChatFinishReasonIsTool(choice.FinishReason) ||
			conversationJSONValuePresent(choice.Delta.ToolCalls) ||
			conversationJSONValuePresent(choice.Delta.FunctionCall)
	case ConversationArchiveProtocolOpenAIResponses:
		var event struct {
			Type string `json:"type"`
			Item struct {
				Type string `json:"type"`
			} `json:"item"`
			Response struct {
				Status string `json:"status"`
				Output []struct {
					Type string `json:"type"`
				} `json:"output"`
			} `json:"response"`
		}
		if json.Unmarshal(payload, &event) != nil {
			return false
		}
		if strings.Contains(strings.ToLower(strings.TrimSpace(event.Type)), "_call") {
			return true
		}
		if strings.EqualFold(strings.TrimSpace(event.Response.Status), "requires_action") {
			return true
		}
		if conversationResponsesOutputTypeIsTool(event.Item.Type) {
			return true
		}
		for _, item := range event.Response.Output {
			if conversationResponsesOutputTypeIsTool(item.Type) {
				return true
			}
		}
		return false
	case ConversationArchiveProtocolGemini:
		return conversationGeminiResponseHasToolCalls(payload)
	default:
		return false
	}
}

func conversationAnthropicToolBlockType(blockType string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(blockType)), "tool_use")
}

func conversationAnthropicStopReasonIsTool(stopReason string) bool {
	return strings.EqualFold(strings.TrimSpace(stopReason), "tool_use")
}

func conversationChatFinishReasonIsTool(finishReason string) bool {
	switch strings.ToLower(strings.TrimSpace(finishReason)) {
	case "tool_calls", "tool_call", "function_call", "tool_use":
		return true
	default:
		return false
	}
}

func conversationResponsesOutputTypeIsTool(outputType string) bool {
	normalized := strings.ToLower(strings.TrimSpace(outputType))
	switch normalized {
	case "", "message", "reasoning":
		return false
	default:
		return strings.HasSuffix(normalized, "_call")
	}
}

func conversationJSONValuePresent(raw json.RawMessage) bool {
	value := bytes.TrimSpace(raw)
	if len(value) == 0 {
		return false
	}
	switch string(value) {
	case "null", "[]", "{}", `""`:
		return false
	default:
		return true
	}
}
