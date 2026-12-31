package harness

// 文件职责：定义进程内插件、能力与调用契约。
// 使用：宿主注入可信上下文，插件只处理业务。边界：无数据库、UI 或传输依赖。

import (
	"context"
	"encoding/json"
	"slices"
)

// Kind 职责：区分权限边界；使用：策略判定；边界：不能从模型参数覆盖。
type Kind string

// ContextMemory 职责：会话内前台管理；使用：仅上下文插件；边界：无业务写入权。
const ContextMemory Kind = "context_memory"

// 职责：固定可执行能力类别；使用：静态和反射提供方共用；边界：未知类别拒绝。
const (
	Coordination Kind = "coordination" // 仅限已授权聊天会话内的规划调度。
	BoxRead      Kind = "box_read"     // 盒子读取。
	BoxWrite     Kind = "box_write"    // 盒子独立权限域写入。
	GameQuery    Kind = "game_query"   // 游戏查询。
	GameAction   Kind = "game_action"  // 游戏动作。
	GameStream   Kind = "game_stream"  // 游戏订阅。
)

// PluginMeta 职责：聚合插件标识和默认配置；使用：装配及配置视图；边界：元数据不持有运行资源。
type PluginMeta struct {
	Optional                        bool // 仅隔离冷启动挂载错误。
	ID, Name, Description, Category string
	DefaultEnabled                  bool
}

// Plugin 职责：声明挂载和卸载生命周期；使用：宿主按开关装配；边界：回调期间内核不持锁。
type Plugin interface {
	Manifest() PluginMeta
	Mount(context.Context, *Runtime) error
	Unmount(context.Context) error
}

// Capability 职责：描述唯一能力和参数契约；使用：按 Name 注册、按 ToolName 供模型调用；边界：对外快照剥离 Handler。
type Capability struct {
	CatalogCurrent                                 func() bool     // 内存目录代次守卫，永不向模型投影。
	Skill                                          *Skill          // 游戏桥参考数据和附加断言，独立于供应商输入契约。
	AllowDuringThreat                              bool            // 只展示经过桥端与客户端双重校验的敌情放行标记。
	ForegroundOnly                                 bool            // 仅前台允许调度，例如独立异步任务的启动和停止。
	Name, ToolName, DisplayName, Description       string          // 原名、模型别名和展示文案。
	PluginID, Group, GroupName, Domain             string          // 所属插件、发现组与独立授权域。
	Kind                                           Kind            // 业务类别决定适用策略。
	Provider                                       string          // 提供方身份。
	Major                                          int             // 契约主版本。
	ReadOnly, Destructive, RequiresSession, Hidden bool            // 声明特征，隐藏优先。
	Effect, RiskLevel, Prompt                      string          // 副作用、风险与业务提示。
	Tags, Dependencies                             []string        // 分类及硬依赖。
	InputSchema                                    json.RawMessage // 内联输入契约。
	Handler                                        InvokeFunc      // 只由受控入口调用。
}

// BackgroundReadable 职责：限定只读后台任务可获得的能力；使用：分派和调用入口双重复核；边界：只认类别，不接受写工具自行声明 ReadOnly 提权。
func (c Capability) BackgroundReadable() bool {
	return !c.Destructive && !c.ForegroundOnly && (c.Kind == BoxRead || c.Kind == GameQuery || c.Kind == GameStream)
}

// copy 职责：隔离所有可变元数据；使用：注册与发现；边界：调用方不能通过副本取得处理函数。
func (c Capability) copy() Capability {
	c.Handler = nil
	c.Skill = c.Skill.clone()
	c.InputSchema = slices.Clone(c.InputSchema)
	c.Tags = slices.Clone(c.Tags)
	c.Dependencies = slices.Clone(c.Dependencies)
	return c
}

// InvokeRequest 职责：绑定一次调用；使用：服务填入身份，内核写入真实名称、档位和版本；边界：Arguments 只含业务参数。
type InvokeRequest struct {
	Scope    ContextScope    // 宿主绑定的当前工作区。
	Revision ContextRevision // 请求发出时的授权版本。
	Round    int             // 前台轮次。

	BackgroundRead                     bool                // 只读子任务强制收窄，模型参数无法覆盖。
	SessionID, GroupID, UserID, CallID string              // 可信聊天会话、请求组、用户和调用标识。
	CapabilityName                     string              // 入口接受唯一别名或真实名称。
	Arguments                          json.RawMessage     // 最大一兆字节。
	Stage                              GamePermissionStage // 从本次注册快照获取。
	RegistryVersion                    uint64              // 防止已过期的调用继续提交。
}

// InvokeFunc 职责：运行内存处理函数；使用：插件注册；边界：任务句柄原样返回，不封装协议消息。
type InvokeFunc func(context.Context, InvokeRequest) (any, error)

// InvokeResult 职责：区分业务值、策略拒绝和执行错误；使用：宿主输出与审计；边界：仅最终模型边界编码。
type InvokeResult struct {
	Value   any      // 真实返回值，包括异步任务。
	Failure *Failure // 统一策略错误。
	Err     error    // 业务执行错误。
}

// HookPipeline 职责：提供上下文补充、附加限制和结果观测；使用：装配时注入；边界：只允许进一步拒绝，不接受授权覆盖。
type HookPipeline struct {
	ValidateReference func(context.Context, ContextScope, ContextRevision, string) bool // 宿主复核私有引用归属。

	SelectContext func(context.Context, ContextInput) (ContextPlan, error)
	ObserveBatch  func(context.Context, ContextBatch)

	VisibleInSession func(sessionID string) bool // 限制本插件进入模型目录的会话，执行入口再次验证。
	BeforeTurn       func(context.Context, InvokeRequest) string
	BeforeInvoke     func(context.Context, InvokeRequest, *Capability) *Failure
	AfterInvoke      func(context.Context, InvokeRequest, InvokeResult)
}
