package audit

// 文件职责：构建模型请求上下文、接口调用摘要与失败日志。
// 使用：service/agent 的 runLoop 在发送请求前记录系统提示词、对话历史与可用工具集，在返回或失败时记录接口摘要与错误。
// 边界：只保存系统提示词、裁剪后的历史消息与工具定义摘要、模型名、端点、状态码、耗时与错误，绝不保存 Authorization 头、API Key 或模型接口原始响应正文。

import (
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/constant/logging"
	agentLLM "DysonSphereBox/helper/agent/llm"
	systemHelper "DysonSphereBox/helper/system"
)

// RecordLLMRequest 记录系统发送给模型的系统提示词、对话历史与可用工具集。
// 职责：把本次实际发送的系统提示词、裁剪后的历史消息（含 MCP 工具结果）、已启用工具定义写入 agent.llm.request；使用：runLoop 每次调用模型前记录；边界：后续请求不再发送系统提示词时不写 systemPrompt 字段，不保存请求头与 API Key，历史消息和工具定义按条数及字段上限裁剪。
func RecordLLMRequest(sessionID, groupID string, round int, model, systemPrompt string, history []agentLLM.Message, tools []agentLLM.ToolDef) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(model); value != "" {
		data["model"] = value
	}
	data["round"] = round
	data["messageCount"] = len(history)
	if value := strings.TrimSpace(systemPrompt); value != "" {
		data["systemPrompt"] = clippedText(redactedText(value), agentConstant.LogContentMaxBytes)
	}
	historyData := make([]map[string]interface{}, 0, len(history))
	for _, message := range history {
		if message.Role == "system" {
			continue
		}
		item := map[string]interface{}{
			"role":    message.Role,
			"content": clippedText(redactedText(message.Content), agentConstant.LogHistoryContentMaxBytes),
		}
		if value := strings.TrimSpace(message.ToolCallID); value != "" {
			item["toolCallId"] = value
		}
		if value := strings.TrimSpace(message.Name); value != "" {
			item["name"] = value
		}
		if len(message.ToolCalls) > 0 {
			toolCalls := make([]map[string]interface{}, 0, len(message.ToolCalls))
			for _, call := range message.ToolCalls {
				callItem := map[string]interface{}{
					"arguments": clippedText(redactedText(call.Function.Arguments), agentConstant.LogArgumentsMaxBytes),
					"name":      strings.TrimSpace(call.Function.Name),
				}
				if value := strings.TrimSpace(call.ID); value != "" {
					callItem["id"] = value
				}
				toolCalls = append(toolCalls, callItem)
			}
			item["toolCalls"] = toolCalls
		}
		historyData = append(historyData, item)
	}
	historyCount := len(historyData)
	data["historyCount"] = historyCount
	historyStart := 0
	if historyCount > agentConstant.LogHistoryMaxItems {
		historyStart = historyCount - agentConstant.LogHistoryMaxItems
		data["historyTruncated"] = true
	}
	data["messages"] = historyData[historyStart:]
	limit := len(tools)
	if limit > agentConstant.LogToolsMaxItems {
		limit = agentConstant.LogToolsMaxItems
	}
	toolNames := make([]string, 0, limit)
	toolData := make([]map[string]interface{}, 0, limit)
	for _, tool := range tools[:limit] {
		name := strings.TrimSpace(tool.Name)
		if name != "" {
			toolNames = append(toolNames, name)
		}
		item := map[string]interface{}{
			"description": clippedText(redactedText(tool.Description), agentConstant.LogToolDescriptionMaxBytes),
			"parameters":  clippedText(redactedText(string(tool.Parameters)), agentConstant.LogToolSchemaMaxBytes),
		}
		if name != "" {
			item["name"] = name
		}
		toolData = append(toolData, item)
	}
	data["toolCount"] = len(tools)
	data["toolNames"] = toolNames
	data["tools"] = toolData
	if len(tools) > limit {
		data["toolsTruncated"] = true
	}
	if len(tools) > 0 {
		data["toolChoice"] = "auto"
	}
	data["result"] = "started"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "发送模型请求",
		Level:       logging.Info,
		Source:      agentConstant.LogSourceAgentLLM,
		Reason:      "系统将系统提示词、对话历史与当前权限下的可用工具集发送给模型，内容按日志上限裁剪",
		Namespace:   agentConstant.LogNamespaceLLM + "." + agentConstant.LogEventLLMRequest,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
	})
}

// RecordAPIResponse 记录模型接口成功返回的元信息摘要。
// 职责：把模型名、端点、HTTP 状态、耗时与轮次写入 agent.llm.apiResponse；使用：runLoop 收到成功响应后调用；边界：不保存请求与响应正文。
func RecordAPIResponse(sessionID, groupID string, round int, model, endpoint string, httpStatus int, durationMs int64) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(model); value != "" {
		data["model"] = value
	}
	if value := strings.TrimSpace(endpoint); value != "" {
		data["endpoint"] = value
	}
	if httpStatus > 0 {
		data["httpStatus"] = httpStatus
	}
	if durationMs >= 0 {
		data["durationMs"] = durationMs
	}
	data["round"] = round
	data["result"] = "success"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "模型接口返回",
		Level:       logging.Info,
		Source:      agentConstant.LogSourceAgentLLM,
		Reason:      "模型接口返回 HTTP 响应，仅记录状态、耗时与轮次摘要，不保存请求和响应正文",
		Namespace:   agentConstant.LogNamespaceLLM + "." + agentConstant.LogEventAPIResponse,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
	})
}

// RecordAPIError 记录模型接口失败。
// 职责：把模型名、端点、HTTP 状态、耗时与错误链写入 agent.llm.apiError；使用：runLoop 模型调用返回错误时调用；边界：错误落盘前由统一日志脱敏，不保存请求头与正文。
func RecordAPIError(sessionID, groupID string, round int, model, endpoint string, httpStatus int, durationMs int64, errText string) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(model); value != "" {
		data["model"] = value
	}
	if value := strings.TrimSpace(endpoint); value != "" {
		data["endpoint"] = value
	}
	if httpStatus > 0 {
		data["httpStatus"] = httpStatus
	}
	if durationMs > 0 {
		data["durationMs"] = durationMs
	}
	data["round"] = round
	data["result"] = "failed"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "模型接口调用失败",
		Level:       logging.Error,
		Source:      agentConstant.LogSourceAgentLLM,
		Reason:      "模型请求、响应解析或服务端状态返回错误，详情见 data.error",
		Namespace:   agentConstant.LogNamespaceLLM + "." + agentConstant.LogEventAPIError,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
		Error:       redactedText(errText),
	})
}
