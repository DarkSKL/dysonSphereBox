package audit

// 文件职责：构建 AI 会话的用户输入、AI 回复、运行失败与取消日志。
// 使用：service/agent 的 SendMessage、runLoop、failRun、cancelRun 在业务节点调用。
// 边界：只负责构造并写入统一系统日志，不修改会话状态，不保存模型请求头和 API Key。

import (
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/constant/logging"
	systemHelper "DysonSphereBox/helper/system"
)

// ToolCallSummary 描述 AI 中间回复里发起的一次工具调用摘要。
// 职责：承载工具名、调用 ID 与裁剪前参数文本；使用：RecordAssistantToolCalls 记录中间回复；边界：不包含工具执行结果。
type ToolCallSummary struct {
	// ID 职责：工具调用标识；使用：与工具结果消息关联；边界：模型生成，可能为空。
	ID string
	// Name 职责：工具名称；使用：区分调用的 MCP 工具；边界：非空时写入日志。
	Name string
	// Arguments 职责：工具调用原始参数文本；使用：日志摘要展示；边界：写入日志前统一裁剪。
	Arguments string
}

// RecordUserInput 记录用户发送到 AI 助手的消息。
// 职责：把用户输入正文与请求组关联写入 agent.chat.userInput；使用：SendMessage 成功追加用户消息后调用；边界：内容按日志上限裁剪，写日志失败不影响发送流程。
func RecordUserInput(sessionID, groupID, messageID, content string) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(messageID); value != "" {
		data["messageId"] = value
	}
	data["content"] = clippedText(content, agentConstant.LogContentMaxBytes)
	data["length"] = len([]rune(content))
	data["result"] = "success"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "用户发送 AI 消息",
		Level:       logging.Info,
		Source:      agentConstant.LogSourceAgent,
		Reason:      "用户在 AI 助手会话中发送消息，正文按日志长度上限裁剪",
		Namespace:   agentConstant.LogNamespaceChat + "." + agentConstant.LogEventUserInput,
		Handler:     logging.User,
		OperationID: groupID,
		Data:        data,
	})
}

// RecordAssistantResponse 记录 AI 最终文本响应。
// 职责：把助手最终回复正文、模型与轮次写入 agent.chat.assistantResponse；使用：runLoop 写入最终助手消息后调用；边界：不保存模型接口原始响应体。
func RecordAssistantResponse(sessionID, groupID, messageID, model, content string, round int) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(messageID); value != "" {
		data["messageId"] = value
	}
	if value := strings.TrimSpace(model); value != "" {
		data["model"] = value
	}
	data["round"] = round
	data["content"] = clippedText(content, agentConstant.LogContentMaxBytes)
	data["length"] = len([]rune(content))
	data["result"] = "success"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "AI 返回响应",
		Level:       logging.Info,
		Source:      agentConstant.LogSourceAgent,
		Reason:      "模型完成本轮回复并写入会话历史，仅记录回复正文与轮次摘要",
		Namespace:   agentConstant.LogNamespaceChat + "." + agentConstant.LogEventAssistantResponse,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
	})
}

// RecordAssistantThinking 记录模型返回的思考内容。
// 职责：把 reasoning_content 等思考文本、模型与轮次写入 agent.chat.assistantThinking；使用：runLoop 收到模型成功响应且存在思考文本时调用；边界：内容按日志上限裁剪，不写回模型历史，不猜测思考过程。
func RecordAssistantThinking(sessionID, groupID, model, reasoning string, round int) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(model); value != "" {
		data["model"] = value
	}
	data["round"] = round
	data["reasoningContent"] = clippedText(reasoning, agentConstant.LogContentMaxBytes)
	data["length"] = len([]rune(reasoning))
	data["result"] = "success"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "AI 思考过程",
		Level:       logging.Info,
		Source:      agentConstant.LogSourceAgent,
		Reason:      "模型返回的思考内容，按日志长度上限裁剪且不写回后续模型请求",
		Namespace:   agentConstant.LogNamespaceChat + "." + agentConstant.LogEventAssistantThinking,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
	})
}

// RecordAssistantToolCalls 记录 AI 中间回复及其发起的工具调用摘要。
// 职责：把助手文本和工具调用列表写入 agent.chat.assistantToolCalls；使用：runLoop 写入带 tool_calls 的中间消息后调用；边界：参数逐项裁剪，不记录工具执行结果。
func RecordAssistantToolCalls(sessionID, groupID, messageID, model, content string, round int, calls []ToolCallSummary) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(messageID); value != "" {
		data["messageId"] = value
	}
	if value := strings.TrimSpace(model); value != "" {
		data["model"] = value
	}
	data["round"] = round
	if content != "" {
		data["content"] = clippedText(content, agentConstant.LogContentMaxBytes)
	}
	limit := len(calls)
	if limit > agentConstant.LogToolCallsMaxItems {
		limit = agentConstant.LogToolCallsMaxItems
	}
	callsData := make([]map[string]interface{}, 0, limit)
	for _, call := range calls[:limit] {
		item := map[string]interface{}{}
		if value := strings.TrimSpace(call.ID); value != "" {
			item["id"] = value
		}
		if value := strings.TrimSpace(call.Name); value != "" {
			item["name"] = value
		}
		item["arguments"] = clippedText(call.Arguments, agentConstant.LogArgumentsMaxBytes)
		callsData = append(callsData, item)
	}
	data["toolCalls"] = callsData
	if len(calls) > limit {
		data["toolCallCount"] = len(calls)
		data["toolCallsTruncated"] = true
	}
	data["result"] = "success"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "AI 发起工具调用",
		Level:       logging.Info,
		Source:      agentConstant.LogSourceAgent,
		Reason:      "模型返回中间回复并请求调用 MCP 工具，参数已按日志长度上限裁剪",
		Namespace:   agentConstant.LogNamespaceChat + "." + agentConstant.LogEventAssistantToolCalls,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
	})
}

// RecordRunFailed 记录 AI 会话本轮执行失败。
// 职责：把运行失败原因写入 agent.chat.runFailed；使用：failRun 追加失败提示后调用；边界：原始错误由统一日志转入 data.error，不泄露请求头。
func RecordRunFailed(sessionID, groupID, message string) {
	data := entryData(sessionID, groupID)
	data["result"] = "failed"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "AI 会话执行失败",
		Level:       logging.Error,
		Source:      agentConstant.LogSourceAgent,
		Reason:      "模型调用、工具循环或工具环境初始化返回错误，详情见 data.error",
		Namespace:   agentConstant.LogNamespaceChat + "." + agentConstant.LogEventRunFailed,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
		Error:       message,
	})
}

// RecordCanceled 记录 AI 回复被停止。
// 职责：把取消事实写入 agent.chat.canceled；使用：cancelRun 追加停止提示后调用；边界：只记录取消结果，不删除已产生的消息与工具日志。
func RecordCanceled(sessionID, groupID string) {
	data := entryData(sessionID, groupID)
	data["result"] = "canceled"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "用户停止 AI 回复",
		Level:       logging.Warn,
		Source:      agentConstant.LogSourceAgent,
		Reason:      "会话运行被用户停止或应用退出取消，已产生的消息与工具结果仍保留",
		Namespace:   agentConstant.LogNamespaceChat + "." + agentConstant.LogEventCanceled,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
	})
}

// RecordLocal 记录用户管理本地推理的操作，供服务层调用，不写入连接凭据和下载链接。
func RecordLocal(action, value string) {
	systemHelper.RecordLogSilently(systemHelper.LogEntry{Action: action, Reason: "本地模型资源与推理管理", Level: logging.Info, Source: agentConstant.LogSourceAgent, Namespace: "agent.local.manage", Handler: logging.User, Data: map[string]any{"resource": value}})
}
