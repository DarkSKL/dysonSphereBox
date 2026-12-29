package agent

// 文件职责：集中定义 AI 会话审计日志使用的命名空间、事件、来源与文本裁剪上限。
// 使用：helper/agent/audit 构造系统日志条目以及 service/agent 记录会话内容时引用。
// 边界：只提供稳定标识与容量阈值，不访问数据库、不决定日志级别或业务是否记录。

// AI 日志命名空间常量组：按会话内容、模型接口与 MCP 操作划分二级模块，前端日志模块通过顶层 agent 前缀筛选。
const (
	// LogNamespaceChat 职责：标识用户输入与 AI 回复日志；使用：helper/agent/audit 拼接事件名；边界：不用于工具调用与模型接口事件。
	LogNamespaceChat = "agent.chat"
	// LogNamespaceLLM 职责：标识模型接口调用日志；使用：记录模型接口摘要和错误；边界：不保存请求与响应正文。
	LogNamespaceLLM = "agent.llm"
	// LogNamespaceMCP 职责：标识 MCP 工具与任务操作日志；使用：记录工具调用、结果与任务通知；边界：不用于普通会话消息。
	LogNamespaceMCP = "agent.mcp"
)

// AI 日志事件名常量组：描述 agent 命名空间下的稳定事件标识。
const (
	// LogEventUserInput 职责：标识用户发送 AI 消息事件；使用：agent.chat.userInput；边界：不保存模型内部提示词。
	LogEventUserInput = "userInput"
	// LogEventAssistantResponse 职责：标识 AI 最终响应事件；使用：agent.chat.assistantResponse；边界：不代表模型接口原始响应体。
	LogEventAssistantResponse = "assistantResponse"
	// LogEventAssistantThinking 职责：标识 AI 思考内容事件；使用：agent.chat.assistantThinking；边界：仅在模型返回思考文本时记录，不写回后续模型请求。
	LogEventAssistantThinking = "assistantThinking"
	// LogEventAssistantToolCalls 职责：标识 AI 中间回复并发起工具调用事件；使用：agent.chat.assistantToolCalls；边界：不包含工具执行结果。
	LogEventAssistantToolCalls = "assistantToolCalls"
	// LogEventRunFailed 职责：标识 AI 会话执行失败事件；使用：agent.chat.runFailed；边界：不替代具体模型或工具错误日志。
	LogEventRunFailed = "runFailed"
	// LogEventCanceled 职责：标识 AI 回复被停止事件；使用：agent.chat.canceled；边界：不表示任务失败或数据回滚。
	LogEventCanceled = "canceled"
	// LogEventLLMRequest 职责：标识系统向模型发送请求事件；使用：agent.llm.request；边界：只保存系统提示词、工具集与历史条数，不保存完整聊天历史。
	LogEventLLMRequest = "request"
	// LogEventAPIResponse 职责：标识模型接口成功返回事件；使用：agent.llm.apiResponse；边界：只记录元信息摘要，不保存正文。
	LogEventAPIResponse = "apiResponse"
	// LogEventAPIError 职责：标识模型接口失败事件；使用：agent.llm.apiError；边界：错误详情沿用统一日志 data.error 结构。
	LogEventAPIError = "apiError"
	// LogEventToolCall 职责：标识 MCP 工具调用开始事件；使用：agent.mcp.toolCall；边界：不保证工具最终成功。
	LogEventToolCall = "toolCall"
	// LogEventToolResult 职责：标识 MCP 工具调用结果事件；使用：agent.mcp.toolResult；边界：结果文本按日志上限裁剪。
	LogEventToolResult = "toolResult"
	// LogEventTaskNotification 职责：标识 MCP 任务终态通知事件；使用：agent.mcp.taskNotification；边界：只保存任务摘要，不保存完整蓝图。
	LogEventTaskNotification = "taskNotification"
	// LogEventTaskCancel 职责：标识 MCP 任务取消事件；使用：agent.mcp.taskCancel；边界：只在任务状态实际发生变化时记录。
	LogEventTaskCancel = "taskCancel"
)

// AI 日志来源常量组：描述日志记录位置，用于前端来源筛选。
const (
	// LogSourceAgent 职责：标识 AI 会话主流程日志来源；使用：用户输入、AI 回复与运行结果；边界：不用于模型接口和 MCP 细粒度事件。
	LogSourceAgent = "backend.agent"
	// LogSourceAgentLLM 职责：标识模型接口日志来源；使用：模型接口返回与失败记录；边界：不记录请求头或密钥。
	LogSourceAgentLLM = "backend.agent.llm"
	// LogSourceAgentMCP 职责：标识 MCP 操作日志来源；使用：工具调用、结果与任务通知；边界：不替代业务服务自身的操作审计。
	LogSourceAgentMCP = "backend.agent.mcp"
)

// AI 日志裁剪上限常量组：避免单条日志超过统一采集器限制后被整条替换。
const (
	// LogContentMaxBytes 职责：限制用户输入与 AI 回复正文的日志字节上限；使用：helper/agent/audit 裁剪文本；边界：超出时追加截断标记。
	LogContentMaxBytes = 15 * 1024
	// LogArgumentsMaxBytes 职责：限制工具调用参数 JSON 的日志字节上限；使用：工具调用与中间回复日志；边界：超出时追加截断标记。
	LogArgumentsMaxBytes = 4 * 1024
	// LogOutputMaxBytes 职责：限制工具结果与任务通知内容的日志字节上限；使用：MCP 结果和通知日志；边界：超出时追加截断标记。
	LogOutputMaxBytes = 15 * 1024
	// LogReasonMaxBytes 职责：限制权限拒绝原因等审计说明的日志字节上限；使用：MCP 权限审计；边界：超出时追加截断标记。
	LogReasonMaxBytes = 1024
	// LogToolCallsMaxItems 职责：限制单条中间回复日志保存的工具调用条数；使用：RecordAssistantToolCalls 裁剪列表；边界：超出时只保留前若干项并标记截断。
	LogToolCallsMaxItems = 32
	// LogToolsMaxItems 职责：限制模型请求日志保存的可用工具条数；使用：RecordLLMRequest 裁剪工具集；边界：超出时只保留前若干项并标记截断。
	LogToolsMaxItems = 64
	// LogToolDescriptionMaxBytes 职责：限制单个工具描述在请求日志中的字节上限；使用：RecordLLMRequest 裁剪描述；边界：超出时追加截断标记。
	LogToolDescriptionMaxBytes = 1024
	// LogToolSchemaMaxBytes 职责：限制单个工具参数 Schema 在请求日志中的字节上限；使用：RecordLLMRequest 裁剪 Schema；边界：超出时追加截断标记。
	LogToolSchemaMaxBytes = 2 * 1024
	// LogHistoryMaxItems 职责：限制模型请求日志保存的历史消息条数；使用：RecordLLMRequest 裁剪对话历史；边界：超出时只保留最近若干条并标记截断。
	LogHistoryMaxItems = 20
	// LogHistoryContentMaxBytes 职责：限制单条历史消息在请求日志中的字节上限；使用：RecordLLMRequest 裁剪消息正文与工具结果；边界：完整工具结果仍以 MCP 工具响应日志为准。
	LogHistoryContentMaxBytes = 8 * 1024
	// LogTruncatedMarker 职责：标识日志文本已按上限裁剪；使用：统一裁剪函数拼接；边界：不参与业务解析。
	LogTruncatedMarker = "\n[已截断]"
)

// LogNamespaceRegistry 职责：标识游戏智能体注册日志；使用：注册审计；边界：仅记录注册决策。
const LogNamespaceRegistry = "agent.registry"

// LogEventTaskRegistered 职责：标识任务注册成功事件；使用：注册审计；边界：与任务完成事件独立。
const LogEventTaskRegistered = "taskRegistered"
