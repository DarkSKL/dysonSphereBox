package constant

// 文件职责：集中定义 AI 助手配置分组、配置键、默认值、会话与任务状态以及工具名常量。
// 使用：service/agent、agent 引擎 与前端设置页通过同一组常量读写配置和识别状态。
// 边界：不读取数据库、不保存运行时状态，也不包含任何业务逻辑。

// ConfigGroup 职责：标识 AI 助手私有配置分组；使用：配置读写与私有配置判断；边界：分组名必须与 helper/system 的私有配置判断保持一致。
const ConfigGroup = "Agent"

// 配置键常量组：描述 Agent 分组下允许保存的配置项。
const (
	// ConfigKeyProvider 职责：保存当前激活的模型服务厂商标识；使用：设置页回显与多厂商切换；边界：空或未知值按 custom 处理。
	ConfigKeyProvider = "Provider"
	// ConfigKeyProviderProfiles 职责：保存按厂商标识隔离的连接档案 JSON；使用：多厂商 Base URL、模型与密钥切换；边界：仅在 Agent 私有配置分组内保存，不返回密钥明文。
	ConfigKeyProviderProfiles = "ProviderProfiles"
	// DefaultProviderID 职责：标识自定义 OpenAI 兼容服务；使用：旧配置缺少厂商标识时的默认值；边界：仅作为存储标识，不代表内置预设。
	DefaultProviderID = "custom"
	// AccountProvider 标识主控内置账号，仅作为选择项，禁止写入第三方档案。
	AccountProvider = "dsbox-account"
	// DSHProvider 标识 DeepSeek Harness 账号通道，仅作为内置选择项，禁止写入第三方档案。
	DSHProvider = "dsh-account"
	// DSHAddress 是 DeepSeek Harness 账号通道固定使用的 Messages 接口根地址。
	DSHAddress = "https://api.deepseek.com/anthropic"
	// LocalProvider 标识盒内引擎，供选择器路由，禁止作为第三方连接编辑。
	LocalProvider = "dsbox-local"
	// LocalAddress 仅用于本地档案身份匹配，不用于发送请求。
	LocalAddress = "http://local.invalid/v1"
	// ConfigKeyDSHModels 缓存最近一次获取的 DeepSeek Harness 可用模型清单。
	ConfigKeyDSHModels = "DSHModels"
	// ConfigKeyDSHSelection 保存 DeepSeek Harness 当前模型与思考档位选择。
	ConfigKeyDSHSelection = "DSHModelSelection"
	// ConfigKeyLocalBackend 保存本地后端偏好，空值自动选择，不保存动态端口。
	ConfigKeyLocalBackend = "LocalBackend"
	// AccountModel 是账号模型的固定展示名，实际模型由服务端选择。
	AccountModel = "DysonSphereBox AI"
	// ConfigKeyBaseURL 职责：保存 OpenAI 兼容接口地址；使用：LLM 客户端拼接 /chat/completions；边界：不包含 API Key。
	ConfigKeyBaseURL = "BaseURL"
	// ConfigKeyModel 职责：保存模型名称；使用：LLM 请求体 model 字段；边界：为空表示未配置。
	ConfigKeyModel = "Model"
	// ConfigKeyPlanningModel 职责：保存独立规划槽引用；使用：Global 运行时解析；边界：空值明确回退对话模型，不保存凭据。
	ConfigKeyPlanningModel = "PlanningModel"
	// ConfigKeyCompanionModel 职责：记录显式轻量槽；使用：正常答复后一次预测；边界：空值禁止模型请求。
	ConfigKeyCompanionModel = "CompanionModel"
	// ConfigKeyAPIKey 职责：保存模型服务密钥；使用：仅后端构造请求头；边界：永远不返回给前端或日志。
	ConfigKeyAPIKey = "APIKey"
	// ConfigKeyAllowModWrite 职责：控制 Mod 域写入工具是否注册；使用：工具过滤与 Handler 二次校验；边界：默认关闭。
	ConfigKeyAllowModWrite = "AllowModWrite"
	// ConfigKeyAllowBlueprintWrite 职责：控制蓝图域写入工具是否注册；使用：工具过滤与 Handler 二次校验；边界：默认关闭。
	ConfigKeyAllowBlueprintWrite = "AllowBlueprintWrite"
	// ConfigKeyAllowMultiplayerWrite 职责：控制联机域写入工具是否注册；使用：工具过滤与 Handler 二次校验；边界：默认关闭。
	ConfigKeyAllowMultiplayerWrite = "AllowMultiplayerWrite"
	// ConfigKeyAllowCommunity 职责：控制社区域全部社区工具执行权限；使用：统一权限网关与 Handler 二次校验；边界：默认关闭，覆盖论坛只读查询、回复与资源市场；关闭时工具仍可被感知但不可执行。
	ConfigKeyAllowCommunity = "AllowCommunity"
	// ConfigKeyAllowGroupMod 职责：Mod 业务组执行权限覆盖项；使用：分组权限继承判断；边界：未配置默认开启，仅由开发人员或服务端配置维护，不提供前端界面；关闭时组内全部工具不可执行。
	ConfigKeyAllowGroupMod = "AllowGroupMod"
	// ConfigKeyAllowGroupGame 控制游戏操作分组执行权限。
	ConfigKeyAllowGroupGame = "AllowGroupGame"
	// ConfigKeyAllowGameWrite 职责：只读兼容旧开关；使用：首次迁移时回退到审批；边界：不能开启自动或禁忌。
	ConfigKeyAllowGameWrite = "AllowGameWrite"
	// ConfigKeyGamePermissionStage 职责：保存游戏授权档位；使用：统一策略快照；边界：不覆盖盒子权限域。
	ConfigKeyGamePermissionStage = "GamePermissionStage"
	// ConfigKeyHarnessPlugins 职责：保存插件、组和单工具开关；使用：恢复装配；边界：不含能力参数。
	ConfigKeyHarnessPlugins = "HarnessPlugins"
	// ConfigKeyAllowGroupBlueprint 职责：蓝图业务组执行权限覆盖项；使用：分组权限继承判断；边界：未配置默认开启，仅由开发人员或服务端配置维护；关闭时组内全部工具不可执行。
	ConfigKeyAllowGroupBlueprint = "AllowGroupBlueprint"
	// ConfigKeyAllowGroupMultiplayer 职责：联机业务组执行权限覆盖项；使用：分组权限继承判断；边界：未配置默认开启，仅由开发人员或服务端配置维护；关闭时组内全部工具不可执行。
	ConfigKeyAllowGroupMultiplayer = "AllowGroupMultiplayer"
	// ConfigKeyAllowGroupSeed 职责：种子业务组执行权限覆盖项；使用：分组权限继承判断；边界：未配置默认开启，仅由开发人员或服务端配置维护；关闭时组内全部工具不可执行。
	ConfigKeyAllowGroupSeed = "AllowGroupSeed"
	// ConfigKeyAllowGroupEncyclopedia 职责：百科业务组执行权限覆盖项；使用：分组权限继承判断；边界：未配置默认开启，仅由开发人员或服务端配置维护；关闭时组内全部工具不可执行。
	ConfigKeyAllowGroupEncyclopedia = "AllowGroupEncyclopedia"
	// ConfigKeyAllowGroupSystem 职责：系统业务组执行权限覆盖项；使用：分组权限继承判断；边界：未配置默认开启，仅由开发人员或服务端配置维护；关闭时组内全部工具不可执行。
	ConfigKeyAllowGroupSystem = "AllowGroupSystem"
	// ConfigKeyAutoResumeEnabled 职责：控制任务终态通知后是否自动恢复对话；使用：会话自动继续策略；边界：空值默认启用。
	ConfigKeyAutoResumeEnabled = "AutoResumeEnabled"
	// ConfigKeyAutoResumeLimit 职责：控制每轮用户消息触发的自动恢复次数上限；使用：会话自动继续策略；边界：空值使用默认值，非法值回退默认值。
	ConfigKeyAutoResumeLimit = "AutoResumeLimit"
)

// 默认值与运行限制常量组：集中描述会话、工具结果与任务容量边界。
const (
	// DefaultMaxSessions 职责：限制会话数量；使用：CreateSession 校验；边界：内存缓存与 SQLite 持久化共用该上限，超出时拒绝新建。
	DefaultMaxSessions = 20
	// DefaultMaxMessages 职责：限制单会话消息数量；使用：追加时裁剪内存，写回时裁剪 SQLite 历史；边界：仅保留最近消息，更旧消息会被丢弃。
	DefaultMaxMessages = 200
	// BoxMaxToolRounds ????????????????
	BoxMaxToolRounds = 16
	// GameMaxToolRounds ????????????????
	GameMaxToolRounds = 32
	// MaxToolResultBytes 职责：限制返回给模型的工具结果大小；使用：结果裁剪；边界：超出追加截断标记。
	MaxToolResultBytes = 32 * 1024

	// MaxUISummaryBytes 限制 UI 工具结果的字节数。游戏结果按 JSON 结构摘要，其他工具沿用各自展示约定。
	MaxUISummaryBytes = 4 * 1024
	// MaxLogTailBytes 职责：限制开服日志工具返回的文本大小；使用：read_headless_log；边界：超出截断尾部。
	MaxLogTailBytes = 4 * 1024
	// MaxBlueprintBytes 职责：限制拼接保存蓝图的字节数；使用：generate 任务保存阶段；边界：超出放弃保存并报错。
	MaxBlueprintBytes = 64 * 1024 * 1024
	// MaxBlueprintTasks 职责：限制内存蓝图任务数量；使用：任务登记时淘汰最旧任务；边界：被淘汰任务结果不可再查询。
	MaxBlueprintTasks = 8
	// BlueprintTaskTTLSeconds 职责：限制蓝图任务保留秒数；使用：任务查询前清理过期记录；边界：过期后返回任务不存在。
	BlueprintTaskTTLSeconds = 30 * 60
	// BlueprintTaskPollIntervalMs 职责：任务句柄建议轮询间隔（毫秒）；使用：CreateTaskResult/Task；边界：主路径依赖通知而非轮询。
	BlueprintTaskPollIntervalMs = 2000
	// BlueprintProgressThrottleMs 职责：生成阶段进度合并节流间隔（毫秒）；使用：working.statusMessage 更新；边界：终态与保存状态不受节流影响。
	BlueprintProgressThrottleMs = 2000
	// AutoResumeDefaultLimit 职责：每轮用户消息默认自动恢复次数上限；使用：配置缺失或非法时回退；边界：避免无限模型调用循环。
	AutoResumeDefaultLimit = 2
	// AutoResumeMaxLimit 职责：自动恢复次数配置允许的最大值；使用：配置读取钳制；边界：防止异常配置导致持续调用模型。
	AutoResumeMaxLimit = 5
	// AutoResumeMaxWaitMs 职责：全局单飞忙碌时自动恢复最长等待毫秒数；使用：超时后仅保留通知不自动恢复；边界：避免长时间悬挂。
	AutoResumeMaxWaitMs = 30 * 1000
	// TaskNoticeRetention 职责：进程内任务通知归属/去重元数据保留数量；使用：任务过期后仍能路由通知；边界：固定小容量。
	TaskNoticeRetention = 64
)

// 事件名常量组：描述后端向前端推送的 Wails 事件。
const (
	// EventSessionUpdated 职责：通知会话列表变化；使用：新增、标题、删除和忙闲转换；边界：不传正文。
	EventSessionUpdated = "agent:sessionUpdated"
	// EventSessionDelta 职责：分发会话增量；使用：按代次与版本顺序追加；边界：丢序时由前端回补快照。
	EventSessionDelta = "agent:sessionDelta"
	// EventBlackboardUpdated 职责：广播会话黑板；使用：按版本更新规划；边界：仅发送有界摘要。
	EventBlackboardUpdated = "agent:blackboardUpdated"
	// EventCompanionUpdated 职责：分发表情和短建议；使用：主控视图；边界：不包含完整聊天历史。
	EventCompanionUpdated = "agent:companionUpdated"
	// EventGameActionUpdated 职责：同步游戏审批和回执变化；使用：对话与宠物视图；边界：按当前用户读取台账。
	EventGameActionUpdated = "agent:gameActionUpdated"
	// EventHarnessChanged 职责：通知工具目录变更；使用：前端按需刷新；边界：不携带工具参数。
	EventHarnessChanged = "agent:harnessChanged"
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
	// StatusAutoResuming 职责：任务终态通知触发的自动继续运行；使用：会话 DTO；边界：首轮模型回复后恢复普通运行状态。
	StatusAutoResuming = "auto_resuming"
	// StatusError 职责：最近一次运行失败；使用：会话 DTO；边界：可继续发送新消息。
	StatusError = "error"
)

// 权限域常量组：描述工具所属权限域。
const (
	// DomainRead 职责：默认只读工具域；使用：始终启用；边界：不接受写入权限控制。
	DomainRead = "read"
	// DomainMod 职责：Mod 写入工具域；使用：AllowModWrite 控制；边界：不包含蓝图或联机操作。
	DomainMod = "mod"
	// DomainBlueprint 职责：蓝图写入工具域；使用：AllowBlueprintWrite 控制；边界：不包含 Mod 或联机操作。
	DomainBlueprint = "blueprint"
	// DomainMultiplayer 职责：联机写入工具域；使用：AllowMultiplayerWrite 控制；边界：不包含账号登录或服务器地址修改。
	DomainMultiplayer = "multiplayer"
	// DomainCommunity 职责：社区论坛工具域；使用：AllowCommunity 统一控制论坛只读查询与回复写入；边界：不包含发帖、举报、删除或本地文件操作。
	DomainCommunity = "community"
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
