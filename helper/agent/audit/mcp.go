package audit

// 文件职责：构建 MCP 工具调用、工具结果、任务通知与任务取消日志。
// 使用：service/agent 的会话循环与 MCP 任务桥在对应业务节点调用。
// 边界：只记录操作摘要并按上限裁剪与脱敏参数、结果和错误文本，不保存完整蓝图、鉴权信息或未经裁剪的大文本。

import (
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/constant/logging"
	systemHelper "DysonSphereBox/helper/system"
)

// ToolAuditContext 描述一次工具调用的审计上下文。
// 职责：统一携带用户、会话、请求组与工具分组元数据；使用：RecordToolCall/RecordToolResult；边界：隐藏工具元数据为空，不泄露隐藏配置。
type ToolAuditContext struct {
	UserID               string
	SessionID            string
	RequestGroupID       string
	ToolName             string
	ToolDisplayName      string
	ToolGroup            string
	ToolGroupDisplayName string
}

// fillToolContextData 把工具审计上下文写入日志结构化数据。
// 使用：工具调用与结果日志；边界：跳过空字段，工具名保持调用方传入值以便追踪直接构造调用。
func fillToolContextData(data map[string]interface{}, ctx ToolAuditContext) {
	if value := strings.TrimSpace(ctx.UserID); value != "" {
		data["userId"] = value
	}
	if value := strings.TrimSpace(ctx.ToolName); value != "" {
		data["toolName"] = value
	}
	if value := strings.TrimSpace(ctx.ToolDisplayName); value != "" {
		data["toolDisplayName"] = value
	}
	if value := strings.TrimSpace(ctx.ToolGroup); value != "" {
		data["toolGroup"] = value
	}
	if value := strings.TrimSpace(ctx.ToolGroupDisplayName); value != "" {
		data["toolGroupDisplayName"] = value
	}
}

// RecordToolCall 记录一次 MCP 工具调用开始。
// 职责：把用户、会话、工具组、工具名、调用 ID 与脱敏参数摘要写入 agent.mcp.toolCall；使用：runLoop 调用统一网关前记录；边界：不预判工具执行结果。
func RecordToolCall(ctx ToolAuditContext, callID, arguments string, round, step int) {
	data := entryData(ctx.SessionID, ctx.RequestGroupID)
	fillToolContextData(data, ctx)
	if value := strings.TrimSpace(callID); value != "" {
		data["callId"] = value
	}
	data["arguments"] = clippedText(redactedText(arguments), agentConstant.LogArgumentsMaxBytes)
	data["round"] = round
	data["step"] = step
	data["result"] = "started"
	systemHelper.RecordLogSilently(systemHelper.LogEntry{
		Action:      "MCP 工具调用",
		Level:       logging.Info,
		Source:      agentConstant.LogSourceAgentMCP,
		Reason:      "AI 发起 MCP 工具调用，参数经脱敏并按日志长度上限裁剪",
		Namespace:   agentConstant.LogNamespaceMCP + "." + agentConstant.LogEventToolCall,
		Handler:     handlerForGroup(ctx.RequestGroupID),
		OperationID: ctx.RequestGroupID,
		Data:        data,
	})
}

// RecordToolResult 记录一次 MCP 工具调用结果与权限校验结论。
// 职责：把工具名、调用 ID、脱敏结果摘要、耗时、权限结果、拒绝原因与错误状态写入 agent.mcp.toolResult；使用：runLoop 收到工具结果后记录；边界：日志失败不影响工具结果回填，输出与错误文本均脱敏裁剪。
func RecordToolResult(ctx ToolAuditContext, callID, output, taskID, errText string, isError bool, durationMs int64, round, step int, permissionResult, denyReason string) {
	data := entryData(ctx.SessionID, ctx.RequestGroupID)
	fillToolContextData(data, ctx)
	if value := strings.TrimSpace(callID); value != "" {
		data["callId"] = value
	}
	if value := strings.TrimSpace(taskID); value != "" {
		data["taskId"] = value
	}
	data["output"] = clippedText(redactedText(output), agentConstant.LogOutputMaxBytes)
	data["durationMs"] = durationMs
	data["isError"] = isError
	data["round"] = round
	data["step"] = step
	if value := strings.TrimSpace(permissionResult); value != "" {
		data["permissionResult"] = value
	}
	if value := strings.TrimSpace(denyReason); value != "" {
		data["denyReason"] = clippedText(redactedText(value), agentConstant.LogReasonMaxBytes)
	}
	level := logging.Info
	action := "MCP 返回工具响应"
	reason := "MCP 工具返回结果并用于回填 AI 会话历史，内容经脱敏并按日志长度上限裁剪"
	if permissionResult == "denied" || permissionResult == "unavailable" {
		level = logging.Warn
		action = "MCP 拒绝工具调用"
		reason = "统一权限网关拒绝工具调用，结果将回填 AI 会话历史并触发停止策略"
		data["result"] = "denied"
	} else if isError {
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
		Handler:     handlerForGroup(ctx.RequestGroupID),
		OperationID: ctx.RequestGroupID,
		Data:        data,
		Error:       redactedText(errText),
	})
}

// RecordTaskNotification 记录 MCP 任务终态通知。
// 职责：把任务 ID、终态状态与通知摘要写入 agent.mcp.taskNotification；使用：handleTaskNotification 在通知写入会话前调用；边界：只记录任务摘要，不包含完整蓝图文本，内容脱敏裁剪。
func RecordTaskNotification(sessionID, groupID, taskID, status, content string, isError bool) {
	data := entryData(sessionID, groupID)
	if value := strings.TrimSpace(taskID); value != "" {
		data["taskId"] = value
	}
	if value := strings.TrimSpace(status); value != "" {
		data["status"] = value
	}
	data["output"] = clippedText(redactedText(content), agentConstant.LogOutputMaxBytes)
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
