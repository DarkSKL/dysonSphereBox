package llm

// 文件职责：验证 DeepSeek Messages 请求序列化与流式解析。使用：离线单元测试；边界：不访问网络或真实账号。

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// TestAnthropicBody 职责：覆盖供应商消息、思考签名、工具调用和工具结果映射。
func TestAnthropicBody(t *testing.T) {
	cfg := Config{Model: "deepseek-flash", Effort: "low", Protocol: ProtocolAnthropic, MaxTokens: 4096}
	body := anthropicRequestBody(cfg, []Message{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "calling", ReasoningContent: "think", ReasoningSignature: "sig", ToolCalls: []ToolCall{{
			ID: "call_1", Function: ToolCallFunction{Name: "lookup", Arguments: `{"q":1}`},
		}}},
		{Role: "tool", ToolCallID: "call_1", Content: "ok"},
	}, []ToolDef{{Name: "lookup", Description: "find", Parameters: json.RawMessage(`{"type":"object"}`)}}, true)
	if body.MaxTokens != 4096 || body.Thinking == nil || body.Thinking.Type != "enabled" || body.OutputConfig == nil || body.OutputConfig.Effort != "low" {
		t.Fatalf("请求参数异常：%+v", body)
	}
	if body.System != "sys" || len(body.Messages) != 3 || len(body.Tools) != 1 {
		t.Fatalf("消息映射异常：%+v", body)
	}
	assistant := body.Messages[1]
	if assistant.Role != "assistant" || len(assistant.Content) != 3 || assistant.Content[0].Type != "thinking" || assistant.Content[0].Signature != "sig" {
		t.Fatalf("助手映射异常：%+v", assistant)
	}
	toolResult := body.Messages[2]
	if toolResult.Role != "user" || len(toolResult.Content) != 1 || toolResult.Content[0].Type != "tool_result" || toolResult.Content[0].ToolUseID != "call_1" {
		t.Fatalf("工具结果映射异常：%+v", toolResult)
	}
	cfg.Effort = ""
	if body := anthropicRequestBody(cfg, nil, nil, true); body.Thinking != nil || body.OutputConfig != nil {
		t.Fatal("无档位时应由服务端使用默认参数")
	}
}

// TestAnthropicStream 职责：覆盖文本、思考签名和工具参数增量聚合。
func TestAnthropicStream(t *testing.T) {
	stream := strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"usage":{"input_tokens":2}}}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		``,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"分析"}}`,
		``,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}`,
		``,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
		``,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"你好"}}`,
		``,
		`data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"call_1","name":"lookup","input":{}}}`,
		``,
		`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"q\":1}"}}`,
		``,
		`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":3}}`,
		``,
		`data: {"type":"message_stop"}`,
		``,
	}, "\n")
	message, err := readAnthropicStream(context.Background(), strings.NewReader(stream), nil)
	if err != nil {
		t.Fatal(err)
	}
	if message.Content != "你好" || message.ReasoningContent != "分析" || message.ReasoningSignature != "sig" {
		t.Fatalf("文本或思考解析异常：%+v", message)
	}
	if len(message.ToolCalls) != 1 || message.ToolCalls[0].Function.Name != "lookup" || message.ToolCalls[0].Function.Arguments != `{"q":1}` {
		t.Fatalf("工具解析异常：%+v", message.ToolCalls)
	}
}

// TestAnthropicEndpoint 职责：验证固定根地址与版本后缀拼接。
func TestAnthropicEndpoint(t *testing.T) {
	if got := anthropicEndpoint("https://api.deepseek.com/anthropic/"); got != "https://api.deepseek.com/anthropic/v1/messages" {
		t.Fatalf("地址异常：%s", got)
	}
	if got := anthropicEndpoint("https://gateway.invalid/v1/"); got != "https://gateway.invalid/v1/messages" {
		t.Fatalf("地址异常：%s", got)
	}
}
