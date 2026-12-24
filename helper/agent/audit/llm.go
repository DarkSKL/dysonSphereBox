package audit

// 文件职责：构建模型接口调用摘要与失败日志。
// 使用：service/agent 的 runLoop 在模型接口返回成功后记录摘要，在调用失败时记录错误。
// 边界：只保存模型名、端点、状态码、耗时与错误，绝不保存 Authorization 头、API Key 或完整请求响应正文。

import (
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/constant/logging"
	systemHelper "DysonSphereBox/helper/system"
)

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
		Error:       errText,
	})
}
