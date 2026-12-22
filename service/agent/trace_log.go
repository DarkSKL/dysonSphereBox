package agent

// 文件职责：定义 AI 助手调试轨迹事件 DTO，并通过 Wails 事件发送到前端 console.log。
// 使用：service/agent 在用户输入、模型 API 调用、工具调用与任务通知时调用 emitTraceLog。
// 边界：仅用于调试打印；不保存密钥/Authorization 头，不改变模型历史与任务状态。

import (
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// TraceLogDTO 描述一条可供前端 console.log 打印的调试轨迹。
// 使用：agent:traceLog 事件载荷；边界：不包含 API Key、请求头，仅包含请求/响应体与调用摘要。
type TraceLogDTO struct {
	// Timestamp 职责：事件时间戳（毫秒）。
	Timestamp int64 `json:"timestamp"`
	// SessionID 职责：所属会话标识。
	SessionID string `json:"sessionId"`
	// GroupID 职责：所属用户请求组标识。
	GroupID string `json:"groupId,omitempty"`
	// Kind 职责：事件类型；user_input/api_request/api_response/api_error/tool_call/tool_result/task_notification。
	Kind string `json:"kind"`
	// Round 职责：模型轮次（从 1 开始）。
	Round int `json:"round,omitempty"`
	// Step 职责：轮次内工具调用步骤（从 1 开始）。
	Step int `json:"step,omitempty"`
	// Name 职责：工具名或模型名。
	Name string `json:"name,omitempty"`
	// CallID 职责：工具调用标识。
	CallID string `json:"callId,omitempty"`
	// Model 职责：模型名；使用：API 请求/响应日志。
	Model string `json:"model,omitempty"`
	// Endpoint 职责：模型接口地址；使用：API 请求/响应日志。
	Endpoint string `json:"endpoint,omitempty"`
	// HTTPStatus 职责：HTTP 状态码；使用：API 响应日志。
	HTTPStatus int `json:"httpStatus,omitempty"`
	// DurationMs 职责：调用耗时（毫秒）；使用：API/工具日志。
	DurationMs int64 `json:"durationMs,omitempty"`
	// RequestJSON 职责：模型 API 请求体 JSON 文本。
	RequestJSON string `json:"requestJson,omitempty"`
	// ResponseJSON 职责：模型 API 响应体文本。
	ResponseJSON string `json:"responseJson,omitempty"`
	// Arguments 职责：工具调用原始参数 JSON 文本。
	Arguments string `json:"arguments,omitempty"`
	// Output 职责：工具结果文本或通知内容。
	Output string `json:"output,omitempty"`
	// Content 职责：用户输入文本。
	Content string `json:"content,omitempty"`
	// Error 职责：错误说明文本。
	Error string `json:"error,omitempty"`
	// IsError 职责：是否失败。
	IsError bool `json:"isError,omitempty"`
	// TaskID 职责：关联异步任务标识。
	TaskID string `json:"taskId,omitempty"`
}

// emitTraceLog 发送调试轨迹事件到前端，由前端 console.log 展开打印。
// 使用：会话输入、模型 API 阶段、工具调用与任务通知处；边界：运行上下文缺失时静默忽略。
func (s *AgentService) emitTraceLog(entry TraceLogDTO) {
	if entry.Timestamp == 0 {
		entry.Timestamp = time.Now().UnixMilli()
	}
	if core.GLOBAL.RuntimeContext == nil {
		return
	}
	runtime.EventsEmit(core.GLOBAL.RuntimeContext, agentConstant.EventTraceLog, entry)
}
