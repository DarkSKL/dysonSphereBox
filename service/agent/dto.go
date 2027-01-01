package agent

// 文件职责：定义 AI 助手对前端暴露的 DTO 与设置请求结构。
// 使用：AgentService 的 Wails 方法返回这些结构，前端 services/agent.ts 消费。
// 边界：不包含 API Key 明文、GORM 模型或持久化字段。

import agentSettings "DysonSphereBox/agent/settings"

// StatusDTO 描述 AI 助手总体状态。
// 使用：聊天页顶部状态与配置引导；边界：不包含密钥与完整配置。
type StatusDTO struct {
	// Version 职责：应用版本号；使用：状态展示；边界：来自 core.Version。
	Version string `json:"version"`
	// Configured 职责：模型连接是否已配置；使用：控制发送入口；边界：BaseURL 与 Model 均非空时为 true。
	Configured bool `json:"configured"`
	// Model 职责：当前模型名；使用：状态展示；边界：未配置时为空。
	Model string `json:"model"`
	// Provider 职责：当前激活的模型服务厂商标识；使用：状态展示与主控模型切换；边界：未配置时为 custom。
	Provider string `json:"provider"`
	// BaseURL 职责：当前接口地址；使用：设置面板回显；边界：不包含密钥。
	BaseURL string `json:"baseUrl"`
	// AllowModWrite 职责：Mod 写入权限开关；使用：设置面板与权限展示；边界：仅后端校验为准。
	AllowModWrite bool `json:"allowModWrite"`
	// GamePermissionStage 职责：显示或设置四档游戏权限；使用：主控设置；边界：不能授予盒子操作权限。
	GamePermissionStage string `json:"gamePermissionStage"`
	// AllowBlueprintWrite 职责：蓝图写入权限开关；使用：设置面板与权限展示；边界：仅后端校验为准。
	AllowBlueprintWrite bool `json:"allowBlueprintWrite"`
	// AllowMultiplayerWrite 职责：联机写入权限开关；使用：设置面板与权限展示；边界：仅后端校验为准。
	AllowMultiplayerWrite bool `json:"allowMultiplayerWrite"`
	// AllowCommunity 职责：社区论坛工具权限开关；使用：设置面板与权限展示；边界：统一控制论坛只读查询与回复写入。
	AllowCommunity bool `json:"allowCommunity"`
	// SessionCount 职责：当前已加载的会话数量；使用：状态展示；边界：包含从 SQLite 恢复的会话，不含已删除会话。
	SessionCount int `json:"sessionCount"`
	// RunningSessionID 职责：当前运行中的会话 ID；使用：状态展示；边界：无运行时为空。
	RunningSessionID string `json:"runningSessionId"`
	// ToolCount 职责：当前可用工具数量；使用：状态展示；边界：随权限开关变化。
	ToolCount int `json:"toolCount"`
	// LastError 职责：最近一次配置或运行错误；使用：状态提示；边界：不包含敏感信息。
	LastError string `json:"lastError,omitempty"`
}

// ProviderProfileDTO 描述单个已保存厂商连接配置的脱敏摘要。
// 使用：SettingsDTO.Profiles 返回给设置页切换厂商时恢复 Base URL、模型与密钥存在状态；边界：不包含 API Key 明文。
type ProviderProfileDTO struct {
	// Label 用于显示连接名称，旧档案回退至厂商名称。
	Label string `json:"label"`
	// Preset 用于识别兼容接口类型，不作为连接主键。
	Preset string `json:"preset"`
	// Timeout 是用户指定的请求秒数，零为默认值。
	Timeout int `json:"timeout"`
	// Models 返回已添加的模型及档位，旧档案可能为空。
	Models []agentSettings.ModelOption `json:"models"`
	// Environment 表示已检测到匹配预设地址的环境密钥，不返回密钥值。
	Environment bool `json:"environment"`
	// Efforts 供主控恢复每个模型的思考等级，空值表示默认。
	Efforts map[string]string `json:"efforts,omitempty"`
	// Provider 职责：厂商标识；使用：设置页匹配预设与草稿；边界：非空。
	Provider string `json:"provider"`
	// BaseURL 职责：该厂商已保存的接口地址；使用：切换厂商时回填；边界：空表示未配置。
	BaseURL string `json:"baseUrl"`
	// Model 职责：该厂商已保存的模型名称；使用：切换厂商时回填；边界：空表示未选择模型。
	Model string `json:"model"`
	// HasAPIKey 职责：该厂商是否已保存密钥；使用：输入框占位提示与密钥复用判断；边界：不返回密钥内容。
	HasAPIKey bool `json:"hasApiKey"`
}

// SettingsDTO 描述模型连接与权限设置。
// 使用：GetSettings/SaveSettings 返回；边界：只返回 HasAPIKey，不回显密钥明文。
type SettingsDTO struct {
	// Provider 职责：当前激活的厂商标识；使用：设置页与主控模型选择器识别当前服务；边界：未配置时为 custom。
	Provider string `json:"provider"`
	// BaseURL 职责：接口地址；使用：设置面板编辑；边界：空表示未配置。
	BaseURL string `json:"baseUrl"`
	// Model 职责：模型名称；使用：设置面板编辑；边界：空表示未配置。
	Model string `json:"model"`
	// AccountEffort 职责：回显已保存的账号模型档位；使用：主控选择器；边界：空值代表默认。
	AccountEffort string `json:"accountEffort,omitempty"`
	// HasAPIKey 职责：当前厂商是否已保存密钥；使用：设置面板占位提示；边界：不返回密钥内容。
	HasAPIKey bool `json:"hasApiKey"`
	// Profiles 职责：各厂商已保存连接配置的脱敏摘要；使用：设置页切换厂商时恢复对应配置；边界：只含是否存在密钥，不含明文。
	Profiles []ProviderProfileDTO `json:"profiles"`
	// AllowModWrite 职责：Mod 写入权限；使用：设置开关；边界：默认 false。
	AllowModWrite bool `json:"allowModWrite"`
	// GamePermissionStage 职责：显示或设置四档游戏权限；使用：主控设置；边界：不能授予盒子操作权限。
	GamePermissionStage string `json:"gamePermissionStage"`
	// AllowBlueprintWrite 职责：蓝图写入权限；使用：设置开关；边界：默认 false。
	AllowBlueprintWrite bool `json:"allowBlueprintWrite"`
	// AllowMultiplayerWrite 职责：联机写入权限；使用：设置开关；边界：默认 false。
	AllowMultiplayerWrite bool `json:"allowMultiplayerWrite"`
	// AllowCommunity 职责：社区论坛工具权限；使用：设置开关；边界：默认 false，统一控制论坛只读查询与回复写入。
	AllowCommunity bool `json:"allowCommunity"`
}

// SaveSettingsRequest 描述保存设置请求。
// 使用：前端设置面板提交；边界：APIKey 为空表示保留该厂商旧值，仅当 Base URL 未变化时可复用。
type SaveSettingsRequest struct {
	// Provider 职责：要保存并激活的厂商标识；使用：多厂商配置写入；边界：为空时沿用当前激活厂商。
	Provider string `json:"provider"`
	// BaseURL 职责：接口地址；使用：保存校验；边界：可为空（表示清除）。
	BaseURL string `json:"baseUrl"`
	// Model 职责：模型名称；使用：保存校验；边界：可为空。
	Model string `json:"model"`
	// Effort 职责：保存账号模型思考档位；使用：账号模型设置；边界：空值保留同一模型的既有设置，default 清除。
	Effort string `json:"effort,omitempty"`
	// APIKey 职责：新密钥；使用：为空保留旧值；边界：不会记录到日志。
	APIKey string `json:"apiKey"`
	// AllowModWrite 职责：Mod 写入权限；使用：保存开关；边界：默认 false。
	AllowModWrite bool `json:"allowModWrite"`
	// GamePermissionStage 职责：显示或设置四档游戏权限；使用：主控设置；边界：不能授予盒子操作权限。
	GamePermissionStage string `json:"gamePermissionStage"`
	// AllowBlueprintWrite 职责：蓝图写入权限；使用：保存开关；边界：默认 false。
	AllowBlueprintWrite bool `json:"allowBlueprintWrite"`
	// AllowMultiplayerWrite 职责：联机写入权限；使用：保存开关；边界：默认 false。
	AllowMultiplayerWrite bool `json:"allowMultiplayerWrite"`
	// AllowCommunity 职责：社区论坛工具权限；使用：保存开关；边界：默认 false，统一控制论坛只读查询与回复写入。
	AllowCommunity bool `json:"allowCommunity"`
}

// ListModelsRequest 描述获取模型列表请求。
// 使用：设置页和主控模型选择器调用 ListModels；边界：APIKey 为空时仅尝试复用同一厂商且在相同 Base URL 下保存的密钥。
type ListModelsRequest struct {
	// Preset 供新建连接获取官方模型目录，仅匹配预设地址时读取环境变量。
	Preset string `json:"preset"`
	// Provider 职责：服务厂商标识；使用：定位已保存密钥并进行缓存分组；边界：为空时沿用当前激活厂商。
	Provider string `json:"provider"`
	// BaseURL 职责：本次请求的接口地址；使用：拼接 /models；边界：必填且必须为 http/https 地址。
	BaseURL string `json:"baseUrl"`
	// APIKey 职责：用户本次输入的密钥；使用：请求 Authorization 头；边界：为空时可复用该厂商已保存密钥，不返回前端。
	APIKey string `json:"apiKey"`
}

// ModelListDTO 描述模型列表获取结果。
// 使用：ListModels 返回给设置页和主控模型选择器；边界：仅返回模型 ID，不包含请求地址、密钥或原始响应。
type ModelListDTO struct {
	// Models 职责：去重排序后的模型标识列表；使用：模型下拉选择；边界：无模型时返回空数组。
	Models []string `json:"models"`
}

// 使用：会话消息展示与历史回放；边界：Arguments 截断展示，不包含完整大对象。
type ToolCallInfo struct {
	// ID 职责：调用标识；使用：关联 tool 消息；边界：由模型生成。
	ID string `json:"id"`
	// Name 职责：工具名称；使用：展示与回放；边界：snake_case。
	Name string `json:"name"`
	// Arguments 职责：参数摘要文本；使用：折叠展示；边界：截断到 1 KiB。
	Arguments string `json:"arguments"`
}

// ChatMessage 描述会话中的一条消息。
// 使用：SessionDTO 返回与模型历史构造；边界：tool 结果内容已裁剪，不含密钥。
type ChatMessage struct {
	// ID 职责：消息标识；使用：前端列表 key；边界：进程内唯一。
	ID string `json:"id"`
	// Role 职责：角色；使用：区分 user/assistant/tool/notification；边界：notification 为系统任务通知，前端独立卡片展示。
	Role string `json:"role"`
	// Content 职责：文本内容；使用：展示与模型上下文；边界：tool 结果可能已截断。
	Content string `json:"content"`
	// ReasoningContent 职责：提供本次回复的思考文本；使用：前端实时展示；边界：不写入持久化会话历史。
	ReasoningContent string `json:"reasoningContent,omitempty"`
	// ReasoningSignature 职责：保存 Messages 思考块签名；使用：同一渠道后续轮次回传；边界：不返回前端。
	ReasoningSignature string `json:"-"`
	// ToolCalls 职责：助手发起的工具调用；使用：展示调用过程；边界：仅 assistant 消息可有。
	ToolCalls []ToolCallInfo `json:"toolCalls,omitempty"`
	// ToolName 职责：工具名称；使用：tool 消息展示；边界：仅 tool 消息填写。
	ToolName string `json:"toolName,omitempty"`
	// ToolCallID 职责：关联调用标识；使用：模型历史回放；边界：仅 tool 消息填写。
	ToolCallID string `json:"toolCallId,omitempty"`
	// IsError 职责：是否失败；使用：错误样式；边界：仅 tool 消息有效。
	IsError bool `json:"isError,omitempty"`
	// Kind 职责：消息语义类型；使用：前端区分用户、过程、工具、最终回复与系统通知；边界：缺省时由旧消息兼容处理。
	Kind string `json:"kind,omitempty"`
	// GroupID 职责：关联同一次用户请求的消息组；使用：前端聚合对话过程；边界：持久化用于重启后聚合展示，不表示运行态。
	GroupID string `json:"groupId,omitempty"`
	// TaskID 职责：关联后台任务标识；使用：前端将任务通知与任务卡片关联；边界：仅异步任务相关消息填写。
	TaskID string `json:"taskId,omitempty"`
	// Status 职责：消息处理状态；使用：前端展示过程进度与终态；边界：不替代会话级 Status。
	Status string `json:"status,omitempty"`
	// CreatedAt 职责：创建时间戳（毫秒）；使用：排序展示；边界：服务端时间。
	CreatedAt int64 `json:"createdAt"`
}

// SessionDTO 描述完整会话快照。
// 使用：GetSession 返回与事件刷新；边界：标题与消息异步写回，running/status 等运行态仅保留在内存。
type SessionDTO struct {
	AssistantType string `json:"assistantType"`
	// Generation 职责：隔离同标识不同会话实例；使用：增量同步；边界：旧代次不可回放。
	Generation uint64 `json:"generation"`
	// Revision 职责：描述当前快照版本；使用：检测丢帧；边界：只在同代次内比较。
	Revision uint64 `json:"revision"`
	// ID 职责：会话标识；使用：后续操作定位；边界：进程内唯一。
	ID string `json:"id"`
	// Title 职责：会话标题；使用：列表展示；边界：自动生成或用户指定。
	Title string `json:"title"`
	// Running 职责：是否正在运行；使用：禁止重复发送；边界：全局仅一个会话运行。
	Running bool `json:"running"`
	// Status 职责：运行状态；使用：状态提示；边界：idle/thinking/calling_tool/error。
	Status string `json:"status"`
	// Messages 职责：消息列表；使用：渲染聊天记录；边界：最多 DefaultMaxMessages 条。
	Messages []ChatMessage `json:"messages"`
	// CreatedAt 职责：创建时间戳（毫秒）；使用：排序；边界：服务端时间。
	CreatedAt int64 `json:"createdAt"`
	// UpdatedAt 职责：最近更新时间戳（毫秒）；使用：排序；边界：服务端时间。
	UpdatedAt int64 `json:"updatedAt"`
}

// SessionSummaryDTO 描述会话列表项。
// 使用：ListSessions 返回；边界：不包含完整消息。
type SessionSummaryDTO struct {
	AssistantType string `json:"assistantType"`
	// ID 职责：会话标识；使用：切换会话；边界：进程内唯一。
	ID string `json:"id"`
	// Title 职责：会话标题；使用：列表展示；边界：非空。
	Title string `json:"title"`
	// Running 职责：是否运行中；使用：列表状态；边界：全局仅一个为 true。
	Running bool `json:"running"`
	// Status 职责：运行状态；使用：列表状态；边界：同 SessionDTO。
	Status string `json:"status"`
	// MessageCount 职责：消息数量；使用：列表摘要；边界：包含工具消息。
	MessageCount int `json:"messageCount"`
	// UpdatedAt 职责：最近更新时间戳（毫秒）；使用：排序；边界：服务端时间。
	UpdatedAt int64 `json:"updatedAt"`
}

// BlueprintTaskDTO 描述一个异步蓝图生成任务摘要。
// 使用：聊天页任务卡片与 GetBlueprintTask/ListBlueprintTasks 返回；边界：不包含完整蓝图文本与量化 plan。
type BlueprintTaskDTO struct {
	// TaskID 职责：任务标识；使用：查询与事件匹配；边界：进程内唯一。
	TaskID string `json:"taskId"`
	// Status 职责：任务状态；使用：展示进度；边界：queued/running/saving/succeeded/failed/canceled。
	Status string `json:"status"`
	// PlanID 职责：来源量化方案指纹；使用：展示；边界：不保存完整 plan。
	PlanID string `json:"planId"`
	// Mode 职责：生成模式；使用：展示；边界：1～4。
	Mode int `json:"mode"`
	// Density 职责：布局密度；使用：展示；边界：standard/dense。
	Density string `json:"density"`
	// Name 职责：蓝图标题；使用：展示；边界：可为自动名称。
	Name string `json:"name"`
	// SaveName 职责：保存名称；使用：展示；边界：为空表示未请求自动保存。
	SaveName string `json:"saveName,omitempty"`
	// ParentID 职责：保存目录；使用：展示；边界：为空表示根目录。
	ParentID string `json:"parentId,omitempty"`
	// Message 职责：状态说明；使用：展示；边界：不含完整蓝图。
	Message string `json:"message"`
	// SaveError 职责：最近保存失败原因；使用：提示重试；边界：保存成功后清空。
	SaveError string `json:"saveError,omitempty"`
	// Warnings 职责：生成警告摘要；使用：展示；边界：最多 20 条。
	Warnings []string `json:"warnings,omitempty"`
	// BuildingCount 职责：建筑数量；使用：结果摘要；边界：成功前为 0。
	BuildingCount int `json:"buildingCount"`
	// Areas 职责：区域数量；使用：结果摘要；边界：成功前为 0。
	Areas int `json:"areas"`
	// BlueprintLength 职责：蓝图文本字节数；使用：结果摘要；边界：不返回蓝图文本。
	BlueprintLength int `json:"blueprintLength"`
	// SourcePlanID 职责：结果记录的来源方案指纹；使用：结果摘要；边界：来自生成结果。
	SourcePlanID string `json:"sourcePlanId"`
	// Saved 职责：是否已保存到资源库；使用：状态展示；边界：保存成功才为 true。
	Saved bool `json:"saved"`
	// BlueprintItemID 职责：保存后的资源库蓝图条目 ID；使用：后续操作；边界：未保存时为空。
	BlueprintItemID string `json:"blueprintItemId,omitempty"`
	// CreatedAt 职责：创建时间戳（毫秒）；使用：排序；边界：服务端时间。
	CreatedAt int64 `json:"createdAt"`
	// UpdatedAt 职责：最近更新时间戳（毫秒）；使用：刷新；边界：服务端时间。
	UpdatedAt int64 `json:"updatedAt"`
	// FinishedAt 职责：终态时间戳（毫秒）；使用：TTL 判断；边界：非终态为 0。
	FinishedAt int64 `json:"finishedAt,omitempty"`
}

// ToolInfoDTO 描述一个前端可见工具及其执行权限状态。
// 使用：ListTools 返回给前端展示权限与能力；边界：不包含 Handler、隐藏配置、提示词、参数 Schema 或内部权限原因。
type ToolInfoDTO struct {
	// Name 职责：工具名称；使用：展示；边界：snake_case。
	Name string `json:"name"`
	// DisplayName 职责：工具显示名称；使用：前端标题与权限说明；边界：来自工具元数据，缺失时回退为 Name。
	DisplayName string `json:"displayName"`
	// Description 职责：工具说明；使用：展示；边界：来自注册表。
	Description string `json:"description"`
	// Group 职责：业务分组标识；使用：前端分组展示；边界：不暴露隐藏配置。
	Group string `json:"group"`
	// GroupName 职责：业务分组显示名称；使用：前端展示；边界：未知分组回退为分组标识。
	GroupName string `json:"groupName"`
	// Domain 职责：权限域；使用：展示只读/写入类别；边界：read/community/mod/blueprint/multiplayer。
	Domain string `json:"domain"`
	// ReadOnly 职责：是否只读；使用：展示；边界：仅提示。
	ReadOnly bool `json:"readOnly"`
	// Destructive 职责：是否破坏性；使用：展示；边界：仅提示。
	Destructive bool `json:"destructive"`
	// Enabled 职责：当前是否可执行；使用：展示权限开关效果；边界：同时受组权限与工具权限控制，隐藏工具不会出现在列表。
	Enabled bool `json:"enabled"`
	// PermissionKey 职责：权限状态分类；使用：前端提示受限原因；边界：enabled/disabled/group_disabled，不包含内部配置键或拒绝详情。
	PermissionKey string `json:"permissionKey"`
}

// LocalModelDTO 返回本地资源状态，供设置页展示，不含路径、端口和凭据。
type LocalModelDTO struct {
	// Sizes 记录下载包或用户导入文件的实际字节数。
	Sizes map[string]int64 `json:"sizes"`
	// Engines 表示各后端是否已安装。
	Engines map[string]bool `json:"engines"`
	// TransferID 标识当前下载项，空值代表无网络下载。
	TransferID string `json:"transferId"`

	// Installed 表示当前偏好下存在可用的引擎入口。
	Installed bool `json:"installed"`
	// Recommended 为自动检测或手动选择的下载后端。
	Recommended string `json:"recommended"`
	// Models 为已安装模型文件名，供选择器使用。
	Models []string `json:"models"`
	// Backend 为下次加载使用的后端偏好。
	Backend string `json:"backend"`
	// Loaded 是已加载模型，未启动为空。
	Loaded string `json:"loaded"`
	// Running 为当前引擎后端，未启动为空。
	Running string `json:"running"`
	// Busy 表示加载或资源安装尚未结束。
	Busy bool `json:"busy"`
	// Installing 用于区分安装与模型加载。
	Installing bool `json:"installing"`
	// Bytes 为本次安装已读取字节数，结束后清零。
	Bytes int64 `json:"bytes"`
}
