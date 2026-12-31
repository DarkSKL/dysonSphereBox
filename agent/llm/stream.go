package llm

// 文件职责：解析 OpenAI 兼容 SSE 事件并聚合助手消息。
// 使用：聊天客户端处理流式响应；可选观察者同步接收已累积文本。
// 边界：只处理首个候选，工具片段完成前不交付执行层，拒绝被截断的流。

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
)

// streamDelta 职责：保存单帧助手增量；使用：SSE 解码；边界：每帧可以仅有其中一个字段。
type streamDelta struct {
	// Content 职责：增量正文；使用：拼接助手内容；边界：可为空。
	Content string `json:"content"`
	// ReasoningContent 职责：增量思考文本；使用：DeepSeek 兼容回复；边界：可为空。
	ReasoningContent string `json:"reasoning_content"`
	// Reasoning 职责：备用思考文本；使用：其他兼容实现；边界：低于 ReasoningContent 优先级。
	Reasoning string `json:"reasoning"`
	// ToolCalls 职责：携带工具调用片段；使用：按索引拼装；边界：不是可执行的完整调用。
	ToolCalls []streamToolDelta `json:"tool_calls"`
}

// streamToolDelta 职责：保存工具索引和本帧内容；使用：跨帧聚合；边界：省略索引的实现按本帧位置回退。
type streamToolDelta struct {
	// Index 职责：关联同一个工具；使用：并行工具拼装；边界：缺少时使用数组下标。
	Index *int `json:"index"`
	ToolCall
}

// streamTool 职责：累积工具调用；使用：同一工具索引内追加片段；边界：不得在流结束前执行。
type streamTool struct {
	id, name, arguments strings.Builder
	kind                string
}

// streamReply 职责：聚合文本、思考和工具输入；使用：一次 SSE 读取；边界：不跨请求复用。
type streamReply struct {
	usage                                *Usage // 末帧可能只有计量。
	content, reasoningContent, reasoning strings.Builder
	tools                                map[int]*streamTool
	sawChoice, finished                  bool
}

// readStream 职责：读取事件并返回已接收的助手回复；使用：流式聊天；边界：错误返回仅供显示的部分文本，不附带工具调用。
func readStream(ctx context.Context, body io.Reader, update StreamObserver, usage *Usage) (Message, error) {
	reply := streamReply{usage: usage, tools: make(map[int]*streamTool)}
	limited := &io.LimitedReader{R: body, N: maxResponseBytes + 1}
	scanner := bufio.NewScanner(limited)
	scanner.Buffer(make([]byte, 16<<10), maxResponseBytes+1)

	// 逻辑流：1. 收集 data 行 => 2. 按空行派发 => 3. 识别完成标志或按候选结束状态收束。
	var data []string
	firstLine := true
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return reply.text(), ioFailure(ctx, err, "模型流式响应已中断")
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
			return reply.text(), err
		}
		if done {
			return reply.result()
		}
	}
	if limited.N == 0 {
		return reply.text(), errors.New("模型响应超过大小上限")
	}
	if err := scanner.Err(); err != nil || ctx.Err() != nil {
		return reply.text(), ioFailure(ctx, err, "模型流式响应中断，请稍后重试")
	}
	done, err := reply.accept(strings.Join(data, "\n"), update)
	if err != nil {
		return reply.text(), err
	}
	if done || reply.finished {
		return reply.result()
	}
	return reply.text(), errors.New("模型流式响应提前结束，请稍后重试")
}

// accept 职责：处理一个完整 SSE 数据事件；使用：读取循环；边界：忽略心跳及用量帧，错误帧立即结束。
func (s *streamReply) accept(data string, update StreamObserver) (bool, error) {
	switch strings.TrimSpace(data) {
	case "":
		return false, nil
	case "[DONE]":
		return true, nil
	}
	var frame chatResponse
	if json.Unmarshal([]byte(data), &frame) != nil {
		return false, errors.New("模型流式响应格式无效")
	}
	s.usage.merge(frame.Usage)
	if hasProtocolError(frame.Error) {
		return false, protocolFailure(0, frame.Error, "")
	}
	for _, choice := range frame.Choices {
		if choice.Index != 0 {
			continue
		}
		s.sawChoice = true
		s.finished = s.finished || choice.FinishReason != ""
		delta := choice.Delta
		s.content.WriteString(delta.Content)
		s.reasoningContent.WriteString(delta.ReasoningContent)
		s.reasoning.WriteString(delta.Reasoning)
		for offset, tool := range delta.ToolCalls {
			index := offset
			if tool.Index != nil {
				index = *tool.Index
			}
			if index < 0 {
				return false, errors.New("模型流式工具调用索引无效")
			}
			s.appendTool(index, tool.ToolCall)
		}
		if update != nil && (delta.Content != "" || delta.ReasoningContent != "" || delta.Reasoning != "") {
			update(s.text())
		}
		break
	}
	return false, nil
}

// appendTool 职责：累加工具名称、标识和 JSON 参数；使用：按索引处理增量；边界：允许不同工具的片段交替到达。
func (s *streamReply) appendTool(index int, delta ToolCall) {
	call := s.tools[index]
	if call == nil {
		call = &streamTool{}
		s.tools[index] = call
	}
	call.id.WriteString(delta.ID)
	if delta.Type != "" {
		call.kind = delta.Type
	}
	call.name.WriteString(delta.Function.Name)
	call.arguments.WriteString(delta.Function.Arguments)
}

// text 职责：投影当前可见回复；使用：流式刷新与失败收尾；边界：不交付任何尚未确认可执行的工具调用。
func (s *streamReply) text() Message {
	return Message{
		Role: "assistant", Content: s.content.String(),
		ReasoningContent: s.reasoningContent.String(), Reasoning: s.reasoning.String(),
	}
}

// result 职责：收束完整回复并按索引排列工具；使用：收到完成标志时；边界：没有候选视为无效响应。
func (s *streamReply) result() (Message, error) {
	reply := s.text()
	if !s.sawChoice {
		return reply, errors.New("模型响应缺少回复内容")
	}
	indexes := make([]int, 0, len(s.tools))
	for index := range s.tools {
		indexes = append(indexes, index)
	}
	slices.Sort(indexes)
	for _, index := range indexes {
		call := s.tools[index]
		reply.ToolCalls = append(reply.ToolCalls, ToolCall{
			ID: call.id.String(), Type: call.kind,
			Function: ToolCallFunction{Name: call.name.String(), Arguments: call.arguments.String()},
		})
	}
	return assistantReply(reply), nil
}
