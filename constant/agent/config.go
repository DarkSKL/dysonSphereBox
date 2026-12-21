package agent

// 文件职责：集中定义 AI 助手配置分组、配置键、默认值、会话与任务状态以及工具名常量。
// 使用：service/agent、helper/agent 与前端设置页通过同一组常量读写配置和识别状态。
// 边界：不读取数据库、不保存运行时状态，也不包含任何业务逻辑。

// ConfigGroup 职责：标识 AI 助手私有配置分组；使用：配置读写与私有配置判断；边界：分组名必须与 helper/system 的私有配置判断保持一致。
const ConfigGroup = "Agent"

// 配置键常量组：描述 Agent 分组下允许保存的配置项。
const (
	// ConfigKeyBaseURL 职责：保存 OpenAI 兼容接口地址；使用：LLM 客户端拼接 /chat/completions；边界：不包含 API Key。
	ConfigKeyBaseURL = "BaseURL"
	// ConfigKeyModel 职责：保存模型名称；使用：LLM 请求体 model 字段；边界：为空表示未配置。
	ConfigKeyModel = "Model"
	// ConfigKeyAPIKey 职责：保存模型服务密钥；使用：仅后端构造请求头；边界：永远不返回给前端或日志。
	ConfigKeyAPIKey = "APIKey"
	// ConfigKeyAllowModWrite 职责：控制 Mod 域写入工具是否注册；使用：工具过滤与 Handler 二次校验；边界：默认关闭。
	ConfigKeyAllowModWrite = "AllowModWrite"
	// ConfigKeyAllowBlueprintWrite 职责：控制蓝图域写入工具是否注册；使用：工具过滤与 Handler 二次校验；边界：默认关闭。
	ConfigKeyAllowBlueprintWrite = "AllowBlueprintWrite"
	// ConfigKeyAllowMultiplayerWrite 职责：控制联机域写入工具是否注册；使用：工具过滤与 Handler 二次校验；边界：默认关闭。
	ConfigKeyAllowMultiplayerWrite = "AllowMultiplayerWrite"
)

// 默认值与运行限制常量组：集中描述会话、工具结果与任务容量边界。
const (
	// DefaultMaxSessions 职责：限制内存会话数量；使用：CreateSession 校验；边界：超出时拒绝新建。
	DefaultMaxSessions = 20
	// DefaultMaxMessages 职责：限制单会话消息数量；使用：追加消息时裁剪；边界：保留首条系统上下文之外的最旧消息会被丢弃。
	DefaultMaxMessages = 200
	// MaxToolRounds 职责：限制单轮对话中的模型工具调用轮数；使用：会话循环；边界：超出后终止并提示。
	MaxToolRounds = 8
	// MaxToolResultBytes 职责：限制返回给模型的工具结果大小；使用：结果裁剪；边界：超出追加截断标记。
	MaxToolResultBytes = 16 * 1024
	// MaxUISummaryBytes 职责：限制前端展示的工具结果摘要大小；使用：会话消息裁剪；边界：超出追加截断标记。
	MaxUISummaryBytes = 4 * 1024
	// MaxLogTailBytes 职责：限制开服日志工具返回的文本大小；使用：read_headless_log；边界：超出截断尾部。
	MaxLogTailBytes = 4 * 1024
	// MaxBlueprintBytes 职责：限制拼接保存蓝图的字节数；使用：generate 任务保存阶段；边界：超出放弃保存并报错。
	MaxBlueprintBytes = 64 * 1024 * 1024
	// MaxBlueprintTasks 职责：限制内存蓝图任务数量；使用：任务登记时淘汰最旧任务；边界：被淘汰任务结果不可再查询。
	MaxBlueprintTasks = 8
	// BlueprintTaskTTLSeconds 职责：限制蓝图任务保留秒数；使用：任务查询前清理过期记录；边界：过期后返回任务不存在。
	BlueprintTaskTTLSeconds = 30 * 60
)

// 事件名常量组：描述后端向前端推送的 Wails 事件。
const (
	// EventSessionUpdated 职责：会话状态或消息变化事件；使用：前端收到后按会话 ID 拉取快照；边界：载荷只含 sessionId。
	EventSessionUpdated = "agent:sessionUpdated"
	// EventTaskUpdated 职责：异步蓝图任务变化事件；使用：聊天页刷新任务卡片；边界：载荷只含 taskId。
	EventTaskUpdated = "agent:taskUpdated"
)

// 会话状态常量组：描述会话运行状态。
const (
	// StatusIdle 职责：空闲可发送状态；使用：会话 DTO；边界：不等于无历史消息。
	StatusIdle = "idle"
	// StatusThinking 职责：正在等待模型回复；使用：会话 DTO；边界：仅运行中有效。
	StatusThinking = "thinking"
	// StatusCallingTool 职责：正在执行工具；使用：会话 DTO；边界：仅运行中有效。
	StatusCallingTool = "calling_tool"
	// StatusError 职责：最近一次运行失败；使用：会话 DTO；边界：可继续发送新消息。
	StatusError = "error"
)

// 权限域常量组：描述工具所属写入权限域。
const (
	// DomainRead 职责：只读工具域；使用：始终注册；边界：不接受写入权限控制。
	DomainRead = "read"
	// DomainMod 职责：Mod 写入工具域；使用：AllowModWrite 控制；边界：不包含蓝图或联机操作。
	DomainMod = "mod"
	// DomainBlueprint 职责：蓝图写入工具域；使用：AllowBlueprintWrite 控制；边界：不包含 Mod 或联机操作。
	DomainBlueprint = "blueprint"
	// DomainMultiplayer 职责：联机写入工具域；使用：AllowMultiplayerWrite 控制；边界：不包含账号登录或服务器地址修改。
	DomainMultiplayer = "multiplayer"
)

// 蓝图任务状态常量组：描述异步生成任务生命周期。
const (
	// TaskQueued 职责：任务已创建等待执行；使用：任务 DTO；边界：转瞬状态。
	TaskQueued = "queued"
	// TaskRunning 职责：任务正在生成；使用：任务 DTO；边界：不保证实时进度百分比。
	TaskRunning = "running"
	// TaskSaving 职责：任务生成完成正在保存到资源库；使用：任务 DTO；边界：仅提供 saveName 时出现。
	TaskSaving = "saving"
	// TaskSucceeded 职责：任务完成；使用：任务 DTO；边界：可能附带保存失败标记。
	TaskSucceeded = "succeeded"
	// TaskFailed 职责：任务失败；使用：任务 DTO；边界：保留中文错误。
	TaskFailed = "failed"
	// TaskCanceled 职责：任务已取消并丢弃结果；使用：任务 DTO；边界：底层引擎可能仍在运行。
	TaskCanceled = "canceled"
)
