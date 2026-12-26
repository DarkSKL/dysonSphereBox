package audit

// 文件职责：构建 MCP 工具调用、工具结果、任务通知与任务取消日志。
// 使用：service/agent 的会话循环与 MCP 任务桥在对应业务节点调用。
// 边界：只记录操作摘要并按上限裁剪参数与结果，不保存完整蓝图、鉴权信息或未经裁剪的大文本。

import (
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/constant/logging"
	systemHelper "DysonSphereBox/helper/system"
)

// RecordToolCall 记录一次 MCP 工具调用开始。
// 职责：把工具名、调用 ID、参数摘要、轮次与步骤写入 agent.mcp.toolCall；使用：runLoop 调用 MCP Host 前记录；边界：不预判工具执行结果。
func RecordToolCall(sessionID, groupID, callID, toolName, arguments string, round, step int) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(callID); value != "" {
		data["callId"] = value
	}
	if value := strings.TrimSpace(toolName); value != "" {
		data["toolName"] = value
	}
	data["arguments"] = clippedText(arguments, agentConstant.LogArgumentsMaxBytes)
	data["round"] = round
	data["step"] = step
	data["result"] = "started"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "MCP 工具调用",
		Level:       logging.Info,
		Source:      agentConstant.LogSourceAgentMCP,
		Reason:      "AI 发起 MCP 工具调用，参数按日志长度上限裁剪",
		Namespace:   agentConstant.LogNamespaceMCP + "." + agentConstant.LogEventToolCall,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
	})
}

// RecordToolResult 记录一次 MCP 工具调用结果。
// 职责：把工具名、调用 ID、结果摘要、耗时与错误状态写入 agent.mcp.toolResult；使用：runLoop 收到 MCP 工具结果后记录；边界：结果文本按日志上限裁剪，日志失败不影响工具结果回填。
func RecordToolResult(sessionID, groupID, callID, toolName, output, taskID, errText string, isError bool, durationMs int64, round, step int) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(callID); value != "" {
		data["callId"] = value
	}
	if value := strings.TrimSpace(toolName); value != "" {
		data["toolName"] = value
	}
	if value := strings.TrimSpace(taskID); value != "" {
		data["taskId"] = value
	}
	data["output"] = clippedText(output, agentConstant.LogOutputMaxBytes)
	data["durationMs"] = durationMs
	data["isError"] = isError
	data["round"] = round
	data["step"] = step
	level := logging.Info
	action := "MCP 返回工具响应"
	reason := "MCP 工具返回结果并用于回填 AI 会话历史，内容按日志长度上限裁剪"
	if isError {
		level = logging.Error
		action = "MCP 返回工具错误响应"
		reason = "MCP 工具返回错误结果或协议调用失败，错误结果将回填 AI 会话历史，详情见 data.output 与 data.error"
		data["result"] = "failed"
	} else {
		data["result"] = "success"
	}
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      action,
		Level:       level,
		Source:      agentConstant.LogSourceAgentMCP,
		Reason:      reason,
		Namespace:   agentConstant.LogNamespaceMCP + "." + agentConstant.LogEventToolResult,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
		Error:       errText,
	})
}

// RecordTaskNotification 记录 MCP 任务终态通知。
// 职责：把任务 ID、终态状态与通知摘要写入 agent.mcp.taskNotification；使用：handleTaskNotification 在通知写入会话前调用；边界：只记录任务摘要，不包含完整蓝图文本。
func RecordTaskNotification(sessionID, groupID, taskID, status, content string, isError bool) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(taskID); value != "" {
		data["taskId"] = value
	}
	if value := strings.TrimSpace(status); value != "" {
		data["status"] = value
	}
	data["output"] = clippedText(content, agentConstant.LogOutputMaxBytes)
	data["isError"] = isError
	level := logging.Info
	if isError {
		level = logging.Error
		data["result"] = "failed"
	} else {
		data["result"] = "success"
	}
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "MCP 任务状态通知",
		Level:       level,
		Source:      agentConstant.LogSourceAgentMCP,
		Reason:      "MCP 任务进入终态并通知所属会话，仅保存任务摘要，不包含完整蓝图文本",
		Namespace:   agentConstant.LogNamespaceMCP + "." + agentConstant.LogEventTaskNotification,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
	})
}

// RecordTaskCancel 记录 MCP 任务取消操作。
// 职责：把任务 ID 与取消结果写入 agent.mcp.taskCancel；使用：cancelMCPTask 确认任务状态实际变更为取消后调用；边界：任务不存在、无权或已是终态时不记录。
func RecordTaskCancel(sessionID, groupID, taskID string) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(taskID); value != "" {
		data["taskId"] = value
	}
	data["result"] = "success"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "取消 MCP 任务",
		Level:       logging.Info,
		Source:      agentConstant.LogSourceAgentMCP,
		Reason:      "MCP 任务收到取消请求并标记为已取消，后续状态以任务通知为准",
		Namespace:   agentConstant.LogNamespaceMCP + "." + agentConstant.LogEventTaskCancel,
		Handler:     handlerForGroup(groupID),
		OperationID: groupID,
		Data:        data,
	})
}
