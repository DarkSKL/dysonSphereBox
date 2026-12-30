package tasks

// 文件职责：定义进程内异步任务结果和会话归属。
// 使用：工具创建任务并原样交给宿主，在模型输出边界生成句柄。边界：不建立网络会话，不订阅或轮询。

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// 职责：定义任务状态；使用：终态判断；边界：与具体的业务进度分离。
const (
	TaskWorking   = "working"
	TaskCompleted = "completed"
	TaskCancelled = "cancelled"
	TaskFailed    = "failed"
)

// TaskDetailed 职责：汇集任务状态与结果；使用：进程内回调；边界：仅保存摘要。
type TaskDetailed struct {
	// TaskID 职责：任务标识；使用：所有任务协议方法；边界：沿用内部蓝图任务 ID。
	TaskID string
	// Status 职责：任务状态；使用：working/input_required/completed/cancelled/failed。
	Status string
	// StatusMessage 职责：可读进度或结果说明；使用：任务卡片与状态通知。
	StatusMessage string
	// CreatedAt 职责：创建时间戳（毫秒）；使用：ISO8601 序列化。
	CreatedAt int64
	// LastUpdatedAt 职责：最近更新时间戳（毫秒）；使用：ISO8601 序列化。
	LastUpdatedAt int64
	// TTLMs 职责：任务保留毫秒数；使用：任务句柄；边界：nil 序列化为 null。
	TTLMs *int64
	// PollIntervalMs 职责：建议轮询间隔（毫秒）；使用：客户端降级对账；边界：主路径不依赖轮询。
	PollIntervalMs int64
	// ResultText 职责：终态结果 JSON 文本；使用：通知成功结果或取消时的部分结果；边界：不含完整蓝图。
	ResultText string
	// ResultIsError 职责：业务失败标记；使用：completed 状态的 CallToolResult.isError。
	ResultIsError bool
	// ErrorCode 职责：内部错误码；使用：failed 状态。
	ErrorCode int64
	// ErrorMessage 职责：协议/内部异常错误消息；使用：failed 状态。
	ErrorMessage string
}

// TaskResult 职责：保留工具创建的任务句柄；使用：Harness 返回；边界：不能把创建当成任务完成。
type TaskResult struct{ Task TaskDetailed }

// agentSessionIDKey 职责：隔离聊天身份；使用：仅由宿主设置；边界：不从业务参数读取。
type agentSessionIDKey struct{}

// agentGroupIDKey 是请求组 ID 的上下文键；使用：任务创建时继承当前用户请求；边界：缺失时不建立组关联。
type agentGroupIDKey struct{}

// agentToolNameKey 是当前工具调用名称的上下文键；使用：宿主工具入口注入、业务 Handler 记录任务来源；边界：不作为权限凭据。
type agentToolNameKey struct{}

// WithAgentToolName 将工具名放入上下文。
// 使用：宿主调用 Handler 前注入；边界：仅用于任务来源与审计，不参与权限判定。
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
// 使用：AgentService 调用工具前注入；边界：仅用于消息与后台任务关联，不作为鉴权凭据。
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

// formatTaskTime 职责：规范任务显示时刻；使用：模型句柄；边界：没有时间戳时回退当前时间。
func formatTaskTime(ms int64) string {
	if ms <= 0 {
		ms = time.Now().UnixMilli()
	}
	return time.UnixMilli(ms).UTC().Format(time.RFC3339Nano)
}

// HandleJSON 职责：生成模型可用的任务句柄；使用：会话输出；边界：运行期间无需轮询。
func (task TaskDetailed) HandleJSON() string {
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

// NotificationContent 职责：构造终态通知；使用：会话自动恢复；边界：只传任务摘要和业务错误。
func NotificationContent(task TaskDetailed) string {
	payload := map[string]any{
		"type":          "task_notification",
		"taskId":        task.TaskID,
		"status":        task.Status,
		"statusMessage": task.StatusMessage,
		"isError":       task.ResultIsError || task.Status == TaskFailed,
	}
	if strings.TrimSpace(task.ResultText) != "" {
		var result any
		if err := json.Unmarshal([]byte(task.ResultText), &result); err == nil {
			payload["result"] = result
		} else {
			payload["result"] = task.ResultText
		}
	}
	if task.Status == TaskFailed || strings.TrimSpace(task.ErrorMessage) != "" {
		payload["error"] = map[string]any{
			"code":    task.ErrorCode,
			"message": task.ErrorMessage,
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return `{"type":"task_notification","taskId":"` + task.TaskID + `"}`
	}
	return string(raw)
}
