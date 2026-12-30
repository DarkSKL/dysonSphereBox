package llm

// 文件职责：实现 DeepSeek Messages（Anthropic 兼容）请求序列化、SSE 解析与错误翻译。
// 使用：DeepSeek Harness 账号通道通过固定官方端点调用模型；边界：不读取或保存账号凭证，鉴权头由连接请求层注入。

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"
)

// anthropicDefaultMaxTokens 职责：模型未声明输出上限时的默认值；使用：请求 max_tokens；边界：与官方默认兼容。
const anthropicDefaultMaxTokens = 65536

// anthropicRequest 描述 Messages 请求体。
type anthropicRequest struct {
	Model        string                 `json:"model"`
	MaxTokens    int                    `json:"max_tokens"`
	Stream       bool                   `json:"stream"`
	System       string                 `json:"system,omitempty"`
	Messages     []anthropicMessage     `json:"messages"`
	Tools        []anthropicTool        `json:"tools,omitempty"`
	Thinking     *anthropicThinking     `json:"thinking,omitempty"`
	OutputConfig *anthropicOutputConfig `json:"output_config,omitempty"`
}

type anthropicThinking struct {
	Type string `json:"type"`
}

type anthropicOutputConfig struct {
	Effort string `json:"effort"`
}

type anthropicMessage struct {
	Role    string           `json:"role"`
	Content []anthropicBlock `json:"content"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	Thinking  string          `json:"thinking,omitempty"`
	Signature string          `json:"signature,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

// anthropicEndpoint 职责：按官方规则拼装消息接口地址；使用：发送请求前；边界：已包含 /v1 时仅追加 /messages。
func anthropicEndpoint(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	path := base
	if index := strings.Index(path, "://"); index >= 0 {
		rest := path[index+3:]
		if slash := strings.Index(rest, "/"); slash >= 0 {
			path = rest[slash:]
		} else {
			path = ""
		}
	}
	if strings.HasSuffix(path, "/v1") {
		return base + "/messages"
	}
	return base + "/v1/messages"
}

// anthropicRequestBody 职责：将内部消息和工具转换为 Messages 请求体；使用：客户端序列化；边界：忽略无法表示的空消息。
func anthropicRequestBody(cfg Config, messages []Message, tools []ToolDef, stream bool) anthropicRequest {
	body := anthropicRequest{
		Model:     cfg.Model,
		MaxTokens: cfg.MaxTokens,
		Stream:    stream,
	}
	if body.MaxTokens <= 0 {
		body.MaxTokens = anthropicDefaultMaxTokens
	}
	params := AdaptReasoningParameters(cfg)
	if params.ThinkingType != "" {
		body.Thinking = &anthropicThinking{Type: params.ThinkingType}
	}
	if params.AnthropicEffort != "" {
		body.OutputConfig = &anthropicOutputConfig{Effort: params.AnthropicEffort}
	}
	var system []string
	appendMessage := func(role string, blocks []anthropicBlock) {
		if len(blocks) == 0 {
			return
		}
		last := len(body.Messages) - 1
		if last >= 0 && body.Messages[last].Role == role {
			body.Messages[last].Content = append(body.Messages[last].Content, blocks...)
			return
		}
		body.Messages = append(body.Messages, anthropicMessage{Role: role, Content: blocks})
	}
	for _, message := range messages {
		switch message.Role {
		case "system":
			if text := strings.TrimSpace(message.Content); text != "" {
				system = append(system, text)
			}
		case "assistant":
			var blocks []anthropicBlock
			if message.ReasoningContent != "" {
				blocks = append(blocks, anthropicBlock{Type: "thinking", Thinking: message.ReasoningContent, Signature: message.ReasoningSignature})
			}
			if message.Content != "" {
				blocks = append(blocks, anthropicBlock{Type: "text", Text: message.Content})
			}
			for _, call := range message.ToolCalls {
				arguments := strings.TrimSpace(call.Function.Arguments)
				if !json.Valid([]byte(arguments)) || !strings.HasPrefix(arguments, "{") {
					arguments = "{}"
				}
				blocks = append(blocks, anthropicBlock{
					Type: "tool_use", ID: call.ID, Name: call.Function.Name, Input: json.RawMessage(arguments),
				})
			}
			appendMessage("assistant", blocks)
		case "tool":
			appendMessage("user", []anthropicBlock{{
				Type: "tool_result", ToolUseID: message.ToolCallID, Content: message.Content, IsError: false,
			}})
		default:
			if message.Content != "" || message.Role == "user" {
				appendMessage("user", []anthropicBlock{{Type: "text", Text: message.Content}})
			}
		}
	}
	body.System = strings.Join(system, "\n\n")
	if len(tools) > 0 {
		body.Tools = make([]anthropicTool, 0, len(tools))
		for _, tool := range tools {
			schema := tool.Parameters
			if len(schema) == 0 {
				schema = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			body.Tools = append(body.Tools, anthropicTool{Name: tool.Name, Description: tool.Description, InputSchema: schema})
		}
	}
	return body
}

// anthropicStreamBlock 职责：累计单个消息内容块；使用：流式解析；边界：按起始索引排序。
type anthropicStreamBlock struct {
	kind      string
	text      strings.Builder
	thinking  strings.Builder
	signature strings.Builder
	id        string
	name      string
	input     strings.Builder
}

// anthropicStreamReply 职责：聚合 Messages 流式事件；使用：一次 SSE 读取；边界：不跨请求复用。
type anthropicStreamReply struct {
	blocks   map[int]*anthropicStreamBlock
	order    []int
	started  bool
	finished bool
	stop     string
}

// readAnthropicStream 职责：读取 Messages SSE 并返回助手回复；使用：流式聊天；边界：提前结束或协议错误不返回可执行工具调用。
func readAnthropicStream(ctx context.Context, body io.Reader, update StreamObserver) (Message, error) {
	reply := anthropicStreamReply{blocks: map[int]*anthropicStreamBlock{}}
	limited := &io.LimitedReader{R: body, N: maxResponseBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 16<<10), maxResponseBytes+1)
	var data []string
	firstLine := true
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return reply.result().withoutTools(), ioFailure(ctx, err, "模型流式响应已中断")
		}
		line := scanner.Text()
		if firstLine {
			line = strings.TrimPrefix(line, "\ufeff")
			firstLine = false
		}
		if line != "" {
			field, value, _ := strings.Cut(line, ":")
			if field == "data" {
				data = append(data, strings.TrimPrefix(value, " "))
			}
			continue
		}
		done, err := reply.accept(strings.Join(data, "\n"), update)
		data = data[:0]
		if err != nil {
			return reply.result().withoutTools(), err
		}
		if done {
			return reply.result().message()
		}
	}
	if limited.N == 0 {
		return reply.result().withoutTools(), errors.New("模型响应超过大小上限")
	}
	if err := scanner.Err(); err != nil || ctx.Err() != nil {
		return reply.result().withoutTools(), ioFailure(ctx, err, "模型流式响应中断，请稍后重试")
	}
	if len(data) > 0 {
		done, err := reply.accept(strings.Join(data, "\n"), update)
		if err != nil {
			return reply.result().withoutTools(), err
		}
		if done {
			return reply.result().message()
		}
	}
	if reply.finished {
		return reply.result().message()
	}
	return reply.result().withoutTools(), errors.New("模型流式响应提前结束，请稍后重试")
}

// anthropicResult 职责：承载聚合后的内部回复，避免错误路径暴露未完成工具。
type anthropicResult struct {
	content   string
	reasoning string
	signature string
	tools     []ToolCall
}

func (r anthropicResult) withoutTools() Message {
	return Message{Role: "assistant", Content: r.content, ReasoningContent: r.reasoning, ReasoningSignature: r.signature}
}

func (r anthropicResult) message() (Message, error) {
	message := r.withoutTools()
	if len(r.tools) == 0 && message.Content == "" && message.ReasoningContent == "" {
		return message, errors.New("模型响应缺少回复内容")
	}
	message.ToolCalls = r.tools
	return assistantReply(message), nil
}

// accept 职责：处理一个完整 SSE 事件；使用：读取循环；边界：忽略心跳与未知事件，错误事件立即结束。
func (s *anthropicStreamReply) accept(data string, update StreamObserver) (bool, error) {
	if strings.TrimSpace(data) == "" {
		return false, nil
	}
	var event map[string]json.RawMessage
	if json.Unmarshal([]byte(data), &event) != nil {
		return false, errors.New("模型流式响应格式无效")
	}
	eventType := stringField(event, "type")
	switch eventType {
	case "message_start":
		s.started = true
	case "content_block_start":
		index, ok := intField(event, "index")
		if !ok || index < 0 {
			return false, errors.New("模型流式响应格式无效")
		}
		var rawBlock struct {
			Type      string          `json:"type"`
			Text      string          `json:"text"`
			Thinking  string          `json:"thinking"`
			Signature string          `json:"signature"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Input     json.RawMessage `json:"input"`
		}
		if json.Unmarshal(event["content_block"], &rawBlock) != nil {
			return false, errors.New("模型流式响应格式无效")
		}
		block := &anthropicStreamBlock{kind: rawBlock.Type, id: rawBlock.ID, name: rawBlock.Name}
		switch rawBlock.Type {
		case "text":
			block.text.WriteString(rawBlock.Text)
		case "thinking":
			block.thinking.WriteString(rawBlock.Thinking)
			block.signature.WriteString(rawBlock.Signature)
		case "tool_use":
			if len(rawBlock.Input) > 0 && string(rawBlock.Input) != "{}" && string(rawBlock.Input) != "null" {
				block.input.Write(rawBlock.Input)
			}
		default:
			return false, errors.New("模型返回了不支持的响应类型")
		}
		s.blocks[index] = block
		s.order = append(s.order, index)
		s.notify(update)
	case "content_block_delta":
		index, ok := intField(event, "index")
		if !ok {
			return false, errors.New("模型流式响应格式无效")
		}
		block := s.blocks[index]
		if block == nil {
			return false, errors.New("模型流式响应格式无效")
		}
		var delta struct {
			Type        string `json:"type"`
			Text        string `json:"text"`
			Thinking    string `json:"thinking"`
			Signature   string `json:"signature"`
			PartialJSON string `json:"partial_json"`
		}
		if json.Unmarshal(event["delta"], &delta) != nil {
			return false, errors.New("模型流式响应格式无效")
		}
		switch delta.Type {
		case "text_delta":
			if block.kind != "text" {
				return false, errors.New("模型流式响应格式无效")
			}
			block.text.WriteString(delta.Text)
			s.notify(update)
		case "thinking_delta":
			if block.kind != "thinking" {
				return false, errors.New("模型流式响应格式无效")
			}
			block.thinking.WriteString(delta.Thinking)
			s.notify(update)
		case "signature_delta":
			if block.kind != "thinking" {
				return false, errors.New("模型流式响应格式无效")
			}
			block.signature.WriteString(delta.Signature)
		case "input_json_delta":
			if block.kind != "tool_use" {
				return false, errors.New("模型流式响应格式无效")
			}
			block.input.WriteString(delta.PartialJSON)
		default:
			return false, errors.New("模型流式响应格式无效")
		}
	case "content_block_stop":
		// 块内容在结束时已完整累计，无需额外处理。
	case "message_delta":
		var delta struct {
			StopReason string `json:"stop_reason"`
		}
		if json.Unmarshal(event["delta"], &delta) == nil {
			if delta.StopReason != "" {
				s.stop = delta.StopReason
			}
		}
	case "message_stop":
		s.finished = true
		return true, nil
	case "error":
		return false, anthropicErrorFromPayload(event["error"], 0)
	case "ping":
	default:
	}
	return false, nil
}

func (s *anthropicStreamReply) notify(update StreamObserver) {
	if update == nil {
		return
	}
	result := s.result()
	update(result.withoutTools())
}

// result 职责：按块起始顺序收束文本、思考与工具调用；使用：完成或失败收尾；边界：未完成工具参数仍保留在结果内但错误路径会丢弃。
func (s *anthropicStreamReply) result() anthropicResult {
	var result anthropicResult
	indexes := make([]int, 0, len(s.order))
	indexes = append(indexes, s.order...)
	sort.Ints(indexes)
	for _, index := range indexes {
		block := s.blocks[index]
		if block == nil {
			continue
		}
		switch block.kind {
		case "text":
			result.content += block.text.String()
		case "thinking":
			result.reasoning += block.thinking.String()
			result.signature += block.signature.String()
		case "tool_use":
			arguments := strings.TrimSpace(block.input.String())
			if arguments == "" || !json.Valid([]byte(arguments)) {
				arguments = "{}"
			}
			result.tools = append(result.tools, ToolCall{
				ID: block.id, Type: "function",
				Function: ToolCallFunction{Name: block.name, Arguments: arguments},
			})
		}
	}
	return result
}

// readAnthropicJSONReply 职责：解析非流式 Messages 响应；使用：服务端以 JSON 回退时；边界：响应上限与错误分类一致。
func readAnthropicJSONReply(ctx context.Context, body io.Reader) (Message, error) {
	raw, err := io.ReadAll(io.LimitReader(body, maxResponseBytes+1))
	if err != nil {
		return Message{}, ioFailure(ctx, err, "读取模型响应失败，请稍后重试")
	}
	if len(raw) > maxResponseBytes {
		return Message{}, errors.New("模型响应超过大小上限")
	}
	var payload struct {
		Content []struct {
			Type      string          `json:"type"`
			Text      string          `json:"text"`
			Thinking  string          `json:"thinking"`
			Signature string          `json:"signature"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Input     json.RawMessage `json:"input"`
		} `json:"content"`
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return Message{}, errors.New("模型响应不是合法 JSON")
	}
	if len(payload.Error) > 0 && string(payload.Error) != "null" {
		return Message{}, anthropicErrorFromPayload(payload.Error, 0)
	}
	var result anthropicResult
	for _, block := range payload.Content {
		switch block.Type {
		case "text":
			result.content += block.Text
		case "thinking":
			result.reasoning += block.Thinking
			result.signature += block.Signature
		case "tool_use":
			arguments := strings.TrimSpace(string(block.Input))
			if arguments == "" || !json.Valid([]byte(arguments)) {
				arguments = "{}"
			}
			result.tools = append(result.tools, ToolCall{
				ID: block.ID, Type: "function",
				Function: ToolCallFunction{Name: block.Name, Arguments: arguments},
			})
		}
	}
	return result.message()
}

// anthropicResponseFailure 职责：按状态码翻译 Messages 错误；使用：非 2xx 响应；边界：不回显远端正文或请求头。
func anthropicResponseFailure(response *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	return anthropicErrorFromPayload(raw, response.StatusCode)
}

// anthropicErrorFromPayload 职责：将错误载荷和状态映射为固定中文提示；使用：HTTP 错误和流内错误；边界：不泄露账号或模型凭据。
func anthropicErrorFromPayload(raw json.RawMessage, status int) error {
	var envelope struct {
		Type  string `json:"type"`
		Error *struct {
			Type string `json:"type"`
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &envelope)
	errorType := envelope.Type
	if envelope.Error != nil && envelope.Error.Type != "" {
		errorType = envelope.Error.Type
	}
	if status == 0 {
		switch errorType {
		case "authentication_error", "permission_error":
			return errors.New("DeepSeek 账号授权已失效，请重新绑定账号")
		case "rate_limit_error":
			return errors.New("模型请求过于频繁，请稍后重试")
		case "invalid_request_error":
			return errors.New("模型请求无效，请检查模型和对话内容")
		case "overloaded_error", "api_error":
			return errors.New("DeepSeek 模型服务异常，请稍后重试")
		}
		return errors.New("DeepSeek 模型服务返回错误，请稍后重试")
	}
	switch status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
		return errors.New("模型请求无效，请检查模型和对话内容")
	case http.StatusUnauthorized, http.StatusForbidden:
		return errors.New("DeepSeek 账号授权已失效，请重新绑定账号")
	case http.StatusPaymentRequired:
		return errors.New("DeepSeek 账号余额不足，请充值后重试")
	case http.StatusTooManyRequests:
		return errors.New("模型请求过于频繁，请稍后重试")
	}
	if status >= 500 {
		return errors.New("DeepSeek 模型服务异常，请稍后重试")
	}
	return errors.New("DeepSeek 模型服务返回错误，请稍后重试")
}

func stringField(payload map[string]json.RawMessage, key string) string {
	var value string
	_ = json.Unmarshal(payload[key], &value)
	return value
}

func intField(payload map[string]json.RawMessage, key string) (int, bool) {
	var value int
	if err := json.Unmarshal(payload[key], &value); err != nil {
		return 0, false
	}
	return value, true
}
