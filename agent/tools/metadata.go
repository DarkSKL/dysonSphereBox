package tools

// 文件职责：保存工具契约和稳定分组元数据。使用：由生成表、提示词和审计共用。边界：动态游戏目录由独立插件提供。

import (
	"encoding/json"
	"strings"

	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/toolkit"
)

// ToolMeta 描述生成器声明的静态工具元数据。
// 职责：承载工具名称、显示名、说明、业务分组、独立提示词、依赖及开发侧隐藏标记。
// 使用：cmd/mcpgen 生成注册代码时构造；边界：不包含 Handler、Schema 或运行期权限状态。
type ToolMeta struct {
	// Name 职责：工具名；使用：模型路由与唯一标识；边界：snake_case 唯一。
	Name string
	// DisplayName 职责：面向用户与模型的工具显示名；使用：提示词和权限错误说明；边界：中文短名称。
	DisplayName string
	// Description 职责：工具简要功能说明；使用：模型选择与受限工具摘要；边界：单行文本，不包含内部实现。
	Description string
	// Group 职责：业务分组；使用：按需加载、分组权限与分组提示词；边界：不等于权限域。
	Group string
	// Prompt 职责：工具独立使用提示词；使用：PromptBuilder 为可用工具生成完整使用说明；边界：多行文本，不保存密钥。
	Prompt string
	// Dependencies 职责：声明的硬依赖工具名；使用：依赖阻塞判断与提示词协作说明；边界：仅引用未隐藏的其他工具。
	Dependencies []string
	// Hidden 职责：代码级高级隐藏标记；使用：工具注册前过滤；边界：仅开发人员维护，不返回前端。
	Hidden bool
}

// ToolSpec 职责：关联不可变元数据与装配后的工具。使用：注册表导出和权限摘要。边界：对外展示不携带执行函数。
type ToolSpec struct {
	ToolMeta
	Domain      string          // 独立的业务权限域。
	ReadOnly    bool            // 决定盒子能力类型。
	Destructive bool            // 禁止后台只读任务调用。
	InputSchema json.RawMessage // 由生成器内联，供内核校验。
	Handler     toolkit.Handler // 授权后直接调用。
}

// readOnlySpec 职责：绑定普通只读查询。使用：生成表。边界：不扩大其他权限域。
func (s *Registry) readOnlySpec(meta ToolMeta, schema json.RawMessage, handler toolkit.Handler) ToolSpec {
	return s.readOnlyDomainSpec(meta, agentConstant.DomainRead, schema, handler)
}

// readOnlyDomainSpec 职责：绑定受限查询。使用：生成器处理社区等权限域。边界：只读标识不替代业务授权。
func (s *Registry) readOnlyDomainSpec(meta ToolMeta, domain string, schema json.RawMessage, handler toolkit.Handler) ToolSpec {
	return ToolSpec{ToolMeta: meta, Domain: domain, ReadOnly: true, InputSchema: schema, Handler: handler}
}

// writeSpec 职责：登记有副作用的工具。使用：生成器按业务注释调用。边界：实际写入前仍有业务守卫。
func (s *Registry) writeSpec(meta ToolMeta, domain string, destructive bool, schema json.RawMessage, handler toolkit.Handler) ToolSpec {
	return ToolSpec{ToolMeta: meta, Domain: domain, Destructive: destructive, InputSchema: schema, Handler: handler}
}

// GroupInfo 描述一个业务工具组的静态元数据。
// 职责：承载显示名和模型使用的精简分组摘要；使用：动态提示词与列表展示；边界：不包含任何具体工具名、模板占位符或运行期状态。
type GroupInfo struct {
	ID          string // ID 模型发现及工具组开关使用的稳定标识。
	DisplayName string // DisplayName 只用于界面和权限提示。
	Description string // Description 按需发现时提供的能力摘要。
}

// GroupOrder 和 GroupRegistry 职责：从同一份有序声明建立显示顺序和查找索引。使用：提示词与设置页只读。边界：领域目录和权限域独立于业务组。
var GroupOrder, GroupRegistry = indexGroups([]GroupInfo{
	{ID: "encyclopedia", DisplayName: "游戏百科", Description: "图鉴成就数据集"},
	{ID: "system", DisplayName: "系统管理", Description: "存档日志启动"},
	{ID: "mod", DisplayName: "模组管理", Description: "模组与框架"},
	{ID: "blueprint", DisplayName: "蓝图与生产", Description: "量化与蓝图"},
	{ID: "multiplayer", DisplayName: "联机与服务器", Description: "房间与开服"},
	{ID: "community", DisplayName: "社区", Description: "论坛市场"},
	{ID: "seed", DisplayName: "种子查询", Description: "种子星系"},
})

// indexGroups 职责：生成稳定的组序与按名索引。使用：包初始化时执行一次。边界：不读取配置或业务服务。
func indexGroups(groups []GroupInfo) ([]string, map[string]GroupInfo) {
	order := make([]string, len(groups))
	index := make(map[string]GroupInfo, len(groups))
	for i, group := range groups {
		order[i] = group.ID
		index[group.ID] = group
	}
	return order, index
}

// GroupMetadata 职责：返回指定业务组的元数据。
// 使用：显示名查询与提示词生成；边界：未知分组返回空结构并由调用方按不可用处理。
func GroupMetadata(group string) (GroupInfo, bool) {
	info, ok := GroupRegistry[group]
	return info, ok
}

// GroupDisplayName 职责：返回业务组显示名。
// 使用：权限错误与审计；边界：未知分组回退为原始标识，空值返回“未知工具组”。
func GroupDisplayName(group string) string {
	if info, ok := GroupMetadata(group); ok && strings.TrimSpace(info.DisplayName) != "" {
		return info.DisplayName
	}
	trimmed := strings.TrimSpace(group)
	if trimmed == "" {
		return "未知工具组"
	}
	return trimmed
}

// DisplayName 职责：返回工具显示名。
// 使用：提示词、权限错误与审计；边界：未配置显示名时回退为工具名。
func DisplayName(spec ToolSpec) string {
	if name := strings.TrimSpace(spec.DisplayName); name != "" {
		return name
	}
	return spec.Name
}
