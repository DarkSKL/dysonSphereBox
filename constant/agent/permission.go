package agent

// 文件职责：集中定义 MCP 工具统一权限网关的错误码、动作与中文提示。
// 使用：service/agent 权限判定、Host 拦截与审计日志共享；边界：不包含工具元数据或用户数据。

// 工具网关错误码常量组：返回给模型的统一结构化错误码。
const (
	// ToolErrorCodePermissionDenied 职责：普通权限不足；使用：网关拒绝受限工具调用；边界：可包含工具与分组显示名，不包含内部配置。
	ToolErrorCodePermissionDenied = "PERMISSION_DENIED"
	// ToolErrorCodeToolUnavailable 职责：工具不存在或高级隐藏；使用：返回通用不可用结果；边界：不泄露工具是否存在或隐藏信息。
	ToolErrorCodeToolUnavailable = "TOOL_UNAVAILABLE"
	// ToolErrorCodeInvalidArguments 职责：参数结构或安全限制校验失败；使用：网关执行前参数校验；边界：不进入业务 Handler。
	ToolErrorCodeInvalidArguments = "INVALID_ARGUMENTS"
)

// 工具网关动作常量：提示模型与调度层立即中止受限操作。
const ToolErrorActionStop = "STOP"

// 工具网关中文消息常量：供结构化错误与确定性中止回复复用。
const (
	// ToolPermissionDeniedMessage 职责：权限不足标准消息；使用：PERMISSION_DENIED 响应；边界：固定文案。
	ToolPermissionDeniedMessage = "当前未获得该工具的使用权限"
	// ToolUnavailableMessage 职责：工具不可用标准消息；使用：TOOL_UNAVAILABLE 响应；边界：不提供隐藏详情。
	ToolUnavailableMessage = "请求的工具不可用"
	// ToolInvalidArgumentsMessage 职责：参数不合法标准消息；使用：INVALID_ARGUMENTS 响应；边界：详细原因写入日志而非暴露内部结构。
	ToolInvalidArgumentsMessage = "工具参数不合法"
)
