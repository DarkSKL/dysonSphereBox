package mcp

// 文件职责：封装 MCP Tasks 扩展（io.modelcontextprotocol/tasks）的协议类型、上下文身份与 Host 任务桥。
// 使用：service/agent 通过 TaskHandlers 接入任务查询/取消/订阅，工具 Handler 返回 TaskResult 创建任务。
// 边界：业务层不直接依赖 go-sdk 的 Tasks 私有补丁类型；通知只传任务摘要，不传完整蓝图文本。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// MetaKeyAgentSessionID 是 Host 在 tools/call 的 _meta 中传递的聊天会话标识键。
// 使用：AgentService 发起工具调用时注入；边界：仅内部 in-memory Host 使用，后端仍按可信会话存储校验有效性。
const MetaKeyAgentSessionID = "DysonSphereBox/agentSessionId"

// MetaKeyAgentGroupID 是 Host 在 tools/call 的 _meta 中传递的用户请求组标识键。
// 使用：任务通知与消息关联；边界：不作为鉴权凭据，后端从可信会话状态读取权限。
const MetaKeyAgentGroupID = "DysonSphereBox/agentGroupId"

// 任务状态常量组：与 MCP Tasks 扩展的任务生命周期状态保持一致。
const (
	TaskWorking       = "working"
	TaskInputRequired = "input_required"
	TaskCompleted     = "completed"
	TaskCancelled     = "cancelled"
	TaskFailed        = "failed"
)

// ErrTaskNotFound 表示任务不存在、已过期或当前 MCP 会话无权访问。
// 使用：TaskHandlers 回报给 Host，由 Host 映射为 JSON-RPC -32602；边界：不泄露其他任务是否存在。
var ErrTaskNotFound = errors.New("task not found")

// TaskDetailed 是 Host 与业务层交换的任务完整状态。
// 使用：CreateTaskResult、tasks/get 响应、notifications/tasks 通知以及 tasks/get 对账。
type TaskDetailed struct {
	// TaskID 职责：任务标识；使用：所有任务协议方法；边界：沿用内部蓝图任务 ID。
	TaskID string
	// Status 职责：MCP 任务状态；使用：working/input_required/completed/cancelled/failed。
	Status string
	// StatusMessage 职责：可读进度或结果说明；使用：任务卡片与状态通知。
	StatusMessage string
	// CreatedAt 职责：创建时间戳（毫秒）；使用：ISO8601 序列化。
	CreatedAt int64
	// LastUpdatedAt 职责：最近更新时间戳（毫秒）；使用：ISO8601 序列化。
	LastUpdatedAt int64
	// TTLMs 职责：任务保留毫秒数；使用：CreateTaskResult/Task；边界：nil 序列化为 null。
	TTLMs *int64
	// PollIntervalMs 职责：建议轮询间隔（毫秒）；使用：客户端降级对账；边界：主路径不依赖轮询。
	PollIntervalMs int64
	// ResultText 职责：终态结果 JSON 文本；使用：通知成功结果或取消时的部分结果；边界：不含完整蓝图。
	ResultText string
	// ResultIsError 职责：业务失败标记；使用：completed 状态的 CallToolResult.isError。
	ResultIsError bool
	// ErrorCode 职责：协议/内部异常 JSON-RPC 错误码；使用：failed 状态。
	ErrorCode int64
	// ErrorMessage 职责：协议/内部异常错误消息；使用：failed 状态。
	ErrorMessage string
}

// TaskResult 是工具 Handler 返回的任务创建结果。
// 使用：start_blueprint_generation；Host 在客户端声明扩展时转为 CreateTaskResult，否则序列化 Fallback 为旧结果。
type TaskResult struct {
	// Task 职责：初始任务句柄；使用：CreateTaskResult；边界：返回前任务必须已写入存储。
	Task TaskDetailed
	// Fallback 职责：未声明扩展或降级模式下的普通工具结果；使用：保持旧返回结构。
	Fallback any
}

// TaskHandlers 提供服务端任务方法与订阅过滤回调。
// 使用：AgentService 在 ensureHost 时注入；边界：回调不得阻塞或泄露完整蓝图。
type TaskHandlers struct {
	// Get 职责：按 MCP 会话归属查询任务；使用：tasks/get；边界：不存在或无权返回 ErrTaskNotFound。
	Get func(ctx context.Context, ownerMCPID, taskID string) (TaskDetailed, error)
	// Update 职责：处理任务输入响应；使用：tasks/update；边界：蓝图任务不接受输入，可忽略响应。
	Update func(ctx context.Context, ownerMCPID, taskID string, inputResponses map[string]any) error
	// Cancel 职责：协作式取消任务；使用：tasks/cancel；边界：不存在或无权返回 ErrTaskNotFound。
	Cancel func(ctx context.Context, ownerMCPID, taskID string) error
	// CanSubscribe 职责：校验订阅任务归属；使用：subscriptions/listen 的 taskIds 过滤。
	CanSubscribe func(ctx context.Context, ownerMCPID, taskID string) bool
	// OnNotification 职责：接收客户端 notifications/tasks（含 tasks/get 对账结果）。
	OnNotification func(ctx context.Context, task TaskDetailed)
}

// ToolAuthorization 描述统一权限网关的一次校验结果。
// 职责：把拒绝原因与返回给模型的 JSON 传达给 Host；使用：Host.Call 与 invokeTool 拦截；边界：Reason 仅用于内部审计，不发送给模型。
type ToolAuthorization struct {
	Allowed bool
	Content string
	Code    string
	Reason  string
}

// ToolAuthorizeFunc 是 Host 在执行工具前调用的统一权限网关回调。
// 职责：集中校验身份、会话、存在性、隐藏、权限与参数；使用：HostOptions.Authorize；边界：回调返回 Allowed=false 时 Host 不得进入协议调用或业务 Handler。
type ToolAuthorizeFunc func(ctx context.Context, name string, arguments json.RawMessage) ToolAuthorization

// HostOptions 配置内置 Host 的 Tasks 扩展行为与权限网关。
// 使用：AgentService.ensureHost；边界：零值保持旧工具行为，未提供 Authorize 时不做额外网关拦截。
type HostOptions struct {
	// TasksEnabled 职责：启用 MCP Tasks 扩展协商；使用：Server/Client 能力声明与任务订阅。
	TasksEnabled bool
	// Tasks 职责：任务回调集合；使用：tasks/get|update|cancel、订阅过滤与通知接收。
	Tasks TaskHandlers
	// Authorize 职责：统一权限网关回调；使用：Host.Call 与 invokeTool 执行前校验；边界：缺失时不拦截。
	Authorize ToolAuthorizeFunc
}

// agentSessionIDKey 是聊天会话 ID 的上下文键；使用：Host.Call 提取并写入 _meta。
type agentSessionIDKey struct{}

// agentGroupIDKey 是请求组 ID 的上下文键；使用：任务创建时继承当前用户请求；边界：缺失时不建立组关联。
type agentGroupIDKey struct{}

// taskOwnerIDKey 是 MCP 会话归属 ID 的上下文键；使用：Host 工具入口注入、业务 Handler 读取。
type taskOwnerIDKey struct{}

// agentToolNameKey 是当前工具调用名称的上下文键；使用：Host 工具入口注入、业务 Handler 记录任务来源；边界：不作为权限凭据。
type agentToolNameKey struct{}

// WithAgentToolName 将工具名放入上下文。
// 使用：Host.invokeTool 调用 Handler 前注入；边界：仅用于任务来源与审计，不参与权限判定。
func WithAgentToolName(ctx context.Context, name string) context.Context {
	if strings.TrimSpace(name) == "" {
		return ctx
	}
	return context.WithValue(ctx, agentToolNameKey{}, name)
}

// AgentToolNameFromContext 读取当前执行的工具名。
// 使用：异步任务登记来源工具；边界：缺失返回空字符串。
func AgentToolNameFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(agentToolNameKey{}).(string)
	return value
}

// WithAgentSessionID 将聊天会话 ID 放入上下文。
// 使用：AgentService.runLoop 调用工具前；边界：仅用于任务归属与通知路由。
func WithAgentSessionID(ctx context.Context, sessionID string) context.Context {
	if strings.TrimSpace(sessionID) == "" {
		return ctx
	}
	return context.WithValue(ctx, agentSessionIDKey{}, sessionID)
}

// AgentSessionIDFromContext 读取当前工具调用所属聊天会话 ID。
// 使用：service/agent 的蓝图工具；边界：缺失返回空字符串。
func AgentSessionIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(agentSessionIDKey{}).(string)
	return value
}

// WithAgentGroupID 将用户请求组 ID 放入上下文。
// 使用：AgentService 调用 MCP 工具前注入；边界：仅用于消息与后台任务关联，不作为鉴权凭据。
func WithAgentGroupID(ctx context.Context, groupID string) context.Context {
	if strings.TrimSpace(groupID) == "" {
		return ctx
	}
	return context.WithValue(ctx, agentGroupIDKey{}, groupID)
}

// AgentGroupIDFromContext 读取当前工具调用所属用户请求组 ID。
// 使用：异步任务创建与终态通知路由；边界：缺失返回空字符串。
func AgentGroupIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(agentGroupIDKey{}).(string)
	return value
}

// TaskOwnerIDFromContext 读取当前工具调用所属 MCP 会话归属 ID。
// 使用：service/agent 创建任务时记录所有者；边界：缺失返回空字符串。
func TaskOwnerIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	value, _ := ctx.Value(taskOwnerIDKey{}).(string)
	return value
}

func withTaskOwnerID(ctx context.Context, ownerID string) context.Context {
	if strings.TrimSpace(ownerID) == "" {
		return ctx
	}
	return context.WithValue(ctx, taskOwnerIDKey{}, ownerID)
}

// formatTaskTime 将毫秒时间戳转换为 ISO8601 UTC 文本。
// 使用：任务协议序列化；边界：零值回退当前时间。
func formatTaskTime(ms int64) string {
	if ms <= 0 {
		ms = time.Now().UnixMilli()
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339Nano)
}

// parseTaskTime 将 ISO8601 文本转换为毫秒时间戳。
// 使用：客户端解码任务通知；边界：解析失败时回退当前时间。
func parseTaskTime(value string) int64 {
	value = strings.TrimSpace(value)
	if value != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
			return parsed.UnixMilli()
		}
		if parsed, err := time.Parse(time.RFC3339, value); err == nil {
			return parsed.UnixMilli()
		}
	}
	return time.Now().UnixMilli()
}

func toSDKTaskStatus(status string) sdk.TaskStatus {
	switch status {
	case TaskWorking:
		return sdk.TaskStatusWorking
	case TaskInputRequired:
		return sdk.TaskStatusInputRequired
	case TaskCompleted:
		return sdk.TaskStatusCompleted
	case TaskCancelled:
		return sdk.TaskStatusCancelled
	case TaskFailed:
		return sdk.TaskStatusFailed
	default:
		return sdk.TaskStatus(status)
	}
}

func fromSDKTaskStatus(status sdk.TaskStatus) string {
	return string(status)
}

// toSDKDetailed 将业务任务状态转换为 SDK DetailedTask。
// 使用：CreateTaskResult、tasks/get 与 notifications/tasks；边界：不携带完整蓝图文本。
func (task TaskDetailed) toSDKDetailed() sdk.DetailedTask {
	ttl := task.TTLMs
	if ttl != nil {
		value := *ttl
		ttl = &value
	}
	result := sdk.DetailedTask{
		Task: sdk.Task{
			TaskID:         task.TaskID,
			Status:         toSDKTaskStatus(task.Status),
			StatusMessage:  task.StatusMessage,
			CreatedAt:      formatTaskTime(task.CreatedAt),
			LastUpdatedAt:  formatTaskTime(task.LastUpdatedAt),
			TTLMs:          ttl,
			PollIntervalMs: task.PollIntervalMs,
		},
	}
	if task.Status == TaskCompleted || (task.Status == TaskCancelled && task.ResultText != "") {
		text := task.ResultText
		if strings.TrimSpace(text) == "" {
			text = "{}"
		}
		result.Result = &sdk.CallToolResult{
			Content: []sdk.Content{&sdk.TextContent{Text: text}},
			IsError: task.ResultIsError,
		}
	}
	if task.Status == TaskFailed {
		code := task.ErrorCode
		if code == 0 {
			code = jsonrpc.CodeInternalError
		}
		message := strings.TrimSpace(task.ErrorMessage)
		if message == "" {
			message = "任务执行发生协议或内部异常"
		}
		result.Error = &jsonrpc.Error{Code: code, Message: message}
	}
	return result
}

// fromSDKDetailed 将 SDK DetailedTask 转换为业务任务状态。
// 使用：客户端通知、tasks/get 对账与测试；边界：结果只保留文本摘要，忽略非文本内容。
func fromSDKDetailed(taskID string, detailed sdk.DetailedTask) TaskDetailed {
	task := TaskDetailed{
		TaskID:         detailed.TaskID,
		Status:         fromSDKTaskStatus(detailed.Status),
		StatusMessage:  detailed.StatusMessage,
		CreatedAt:      parseTaskTime(detailed.CreatedAt),
		LastUpdatedAt:  parseTaskTime(detailed.LastUpdatedAt),
		PollIntervalMs: detailed.PollIntervalMs,
	}
	if task.TaskID == "" {
		task.TaskID = taskID
	}
	if detailed.TTLMs != nil {
		value := *detailed.TTLMs
		task.TTLMs = &value
	}
	if detailed.Result != nil {
		var builder strings.Builder
		for _, content := range detailed.Result.Content {
			if text, ok := content.(*sdk.TextContent); ok {
				builder.WriteString(text.Text)
			}
		}
		task.ResultText = builder.String()
		task.ResultIsError = detailed.Result.IsError
	}
	if detailed.Error != nil {
		task.ErrorCode = detailed.Error.Code
		task.ErrorMessage = detailed.Error.Message
	}
	return task
}

// clientSupportsTasks 判断客户端能力是否声明了 Tasks 扩展。
// 使用：Host 决定返回 CreateTaskResult 或降级结果；边界：服务端未启用扩展时由调用方另行判断。
func clientSupportsTasks(caps *sdk.ClientCapabilities) bool {
	if caps == nil {
		return false
	}
	_, ok := caps.Extensions[sdk.TasksExtension]
	return ok
}

func mapTaskHandlerError(err error, action string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ErrTaskNotFound) {
		return &jsonrpc.Error{
			Code:    jsonrpc.CodeInvalidParams,
			Message: fmt.Sprintf("Failed to %s task: Task not found", action),
		}
	}
	var wireErr *jsonrpc.Error
	if errors.As(err, &wireErr) {
		return wireErr
	}
	return err
}

func taskFailureResult(err error) *sdk.CallToolResult {
	payload, _ := json.Marshal(map[string]string{"error": err.Error()})
	return &sdk.CallToolResult{
		Content: []sdk.Content{&sdk.TextContent{Text: string(payload)}},
		IsError: true,
	}
}

func taskHandleJSON(task TaskDetailed) string {
	ttl := task.TTLMs
	startedAt := task.CreatedAt
	if startedAt <= 0 {
		startedAt = time.Now().UnixMilli()
	}
	updatedAt := task.LastUpdatedAt
	if updatedAt <= 0 {
		updatedAt = startedAt
	}
	payload := map[string]any{
		"resultType":     "task",
		"taskId":         task.TaskID,
		"status":         task.Status,
		"statusMessage":  task.StatusMessage,
		"createdAt":      formatTaskTime(startedAt),
		"lastUpdatedAt":  formatTaskTime(updatedAt),
		"ttlMs":          ttl,
		"pollIntervalMs": task.PollIntervalMs,
		"note":           "任务正在后台执行；完成后会自动推送任务通知，请不要反复调用查询工具轮询进度。",
	}
	raw, _ := json.Marshal(payload)
	return string(raw)
}
