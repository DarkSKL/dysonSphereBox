package agent

// 文件职责：维护业务工具组的显示名、公共提示词与分组执行权限继承规则。
// 使用：PromptBuilder 生成分组状态、权限网关校验组权限、前端工具列表展示分组名称。
// 边界：分组公共提示词不得引用具体工具名称；隐藏判断由可见性模块负责；不保存用户输入或密钥。

import (
	"strings"

	agentConstant "DysonSphereBox/constant/agent"
)

// toolGroupInfo 描述一个业务工具组的静态元数据。
// 职责：承载显示名、功能概述与组级公共提示词；使用：动态提示词与列表展示；边界：不包含任何具体工具名、模板占位符或运行期状态。
type toolGroupInfo struct {
	ID          string
	DisplayName string
	Description string
	Prompt      string
}

// toolGroupOrder 职责：固定工具组输出顺序；使用：提示词与前端列表稳定排序；边界：新增分组时同步维护。
var toolGroupOrder = []string{
	"encyclopedia",
	"game",
	"system",
	"mod",
	"blueprint",
	"multiplayer",
	"community",
	"seed",
}

// toolGroupRegistry 职责：保存内置业务组元数据；使用：按 group 查询显示名和公共提示词；边界：未知分组不在此表，默认按不可执行处理。
var toolGroupRegistry = map[string]toolGroupInfo{
	"game": {
		ID:          "game",
		DisplayName: "游戏操作",
		Description: "发现游戏插件能力、查询实时游戏状态、预览与执行动作。",
		Prompt:      "先搜索能力并查看参数结构，执行前确认游戏会话和目标，按真实回执说明结果。",
	},

	"encyclopedia": {
		ID:          "encyclopedia",
		DisplayName: "游戏百科",
		Description: "离线图鉴、成就与数据集查询。",
		Prompt:      "仅查询离线内置资料，不读取玩家存档或成就进度；根据返回的条目标识继续查询详情，不得编造资料内容。",
	},
	"system": {
		ID:          "system",
		DisplayName: "系统管理",
		Description: "应用状态、资源概览、存档、日志与启动程序。",
		Prompt:      "只读查询用于获取真实系统状态；写入或启动操作前先确认权限与目标，按真实返回回执说明结果。",
	},
	"mod": {
		ID:          "mod",
		DisplayName: "模组管理",
		Description: "模组搜索、安装、更新、启停与前置框架。",
		Prompt:      "写入前确认目标与依赖关系，遵守安装冲突与取消流程；只读查询与写入操作权限独立判断，失败时如实说明原因。",
	},
	"blueprint": {
		ID:          "blueprint",
		DisplayName: "蓝图与生产",
		Description: "生产量化、蓝图生成、保存与资源库整理。",
		Prompt:      "按需先完成分析和量化再生成或保存；异步任务等待系统通知，不要反复轮询进度；所有结果以真实任务回执为准。",
	},
	"multiplayer": {
		ID:          "multiplayer",
		DisplayName: "联机与服务器",
		Description: "联机链路、房间、大厅与无头服务器。",
		Prompt:      "操作前先确认登录态、连接状态与当前房间身份；房主与成员权限不同，失败时按真实错误反馈，不得虚构房间状态。",
	},
	"community": {
		ID:          "community",
		DisplayName: "社区",
		Description: "论坛帖子、回复与资源市场查询。",
		Prompt:      "只读查询与回复写入由同一社区权限控制；回复前确认目标帖子与正文，遵循内容格式限制，查询失败时不得编造社区内容。",
	},
	"seed": {
		ID:          "seed",
		DisplayName: "种子查询",
		Description: "异步种子搜索与星系查询。",
		Prompt:      "启动前确认种子范围、筛选规则与输出上限；异步任务完成后等待系统通知，人工复查与取消时如实说明已完成进度和部分结果。",
	},
}

// toolGroupMetadata 返回指定业务组的元数据。
// 使用：显示名查询与提示词生成；边界：未知分组返回空结构并由调用方按不可用处理。
func toolGroupMetadata(group string) (toolGroupInfo, bool) {
	info, ok := toolGroupRegistry[group]
	return info, ok
}

// toolGroupDisplayName 返回业务组显示名。
// 使用：权限错误与审计；边界：未知分组回退为原始标识，空值返回“未知工具组”。
func toolGroupDisplayName(group string) string {
	if info, ok := toolGroupMetadata(group); ok && strings.TrimSpace(info.DisplayName) != "" {
		return info.DisplayName
	}
	trimmed := strings.TrimSpace(group)
	if trimmed == "" {
		return "未知工具组"
	}
	return trimmed
}

// toolDisplayName 返回工具显示名。
// 使用：提示词、权限错误与审计；边界：未配置显示名时回退为工具名。
func toolDisplayName(spec toolSpec) string {
	if name := strings.TrimSpace(spec.DisplayName); name != "" {
		return name
	}
	return spec.Name
}

// groupPermissionEnabled 判断业务组是否拥有执行权限。
// 使用：统一权限网关与提示词分组状态；边界：社区组沿用现有 AllowCommunity 开关；其他业务组由开发/服务端配置覆盖，未配置默认开启，异常值默认拒绝。
func (s *AgentService) groupPermissionEnabled(group string) bool {
	if group == "community" {
		return s.readBoolConfig(agentConstant.ConfigKeyAllowCommunity)
	}
	key := ""
	switch group {
	case "game":
		key = agentConstant.ConfigKeyAllowGroupGame
	case "mod":
		key = agentConstant.ConfigKeyAllowGroupMod
	case "blueprint":
		key = agentConstant.ConfigKeyAllowGroupBlueprint
	case "multiplayer":
		key = agentConstant.ConfigKeyAllowGroupMultiplayer
	case "seed":
		key = agentConstant.ConfigKeyAllowGroupSeed
	case "encyclopedia":
		key = agentConstant.ConfigKeyAllowGroupEncyclopedia
	case "system":
		key = agentConstant.ConfigKeyAllowGroupSystem
	default:
		return false
	}
	// 读取配置失败或未配置时视为沿用默认开启（仅业务组覆盖项）；显式配置非布尔值按异常配置默认拒绝。
	trimmed := strings.ToLower(strings.TrimSpace(s.readConfig(key)))
	switch trimmed {
	case "":
		return true
	case "true":
		return true
	case "false":
		return false
	default:
		return false
	}
}

// domainPermissionEnabled 判断工具所属权限域是否开启。
// 使用：单工具执行权限判断；边界：read 域恒允许，其余域读取现有设置开关，缺失或非法值默认拒绝。
func (s *AgentService) domainPermissionEnabled(domain string) bool {
	return s.allowDomain(domain)
}

// isToolExecutable 判断非隐藏工具当前是否可执行。
// 使用：网关、列表与提示词分类；边界：必须同时满足工具组执行权限与工具自身执行权限，调用方应先排除隐藏工具。
func (s *AgentService) isToolExecutable(spec toolSpec) bool {
	if spec.Hidden {
		return false
	}
	if _, ok := toolGroupMetadata(spec.Group); !ok {
		return false
	}
	if !s.groupPermissionEnabled(spec.Group) {
		return false
	}
	return s.domainPermissionEnabled(spec.Domain)
}

// isToolAvailable 判断工具在给定可见性快照下是否完整可执行（含声明依赖）。
// 使用：工具目录、前端列表与提示词可执行分类；边界：隐藏、组权限、工具权限或任一依赖不可执行时返回 false，循环依赖按不可执行处理。
func (s *AgentService) isToolAvailable(spec toolSpec, snapshot visibilitySnapshot) bool {
	return s.isToolAvailableRecursive(spec, snapshot, map[string]bool{})
}

// isToolAvailableRecursive 递归校验声明依赖链。
// 使用：isToolAvailable；边界：使用当前递归路径检测循环，不修改工具元数据。
func (s *AgentService) isToolAvailableRecursive(spec toolSpec, snapshot visibilitySnapshot, path map[string]bool) bool {
	if path[spec.Name] || spec.Hidden || snapshot.isHidden(spec) || !s.isToolExecutable(spec) {
		return false
	}
	path[spec.Name] = true
	defer delete(path, spec.Name)
	for _, dependency := range spec.Dependencies {
		dependencySpec, exists := s.findToolSpec(dependency)
		if !exists || !s.isToolAvailableRecursive(dependencySpec, snapshot, path) {
			return false
		}
	}
	return true
}
