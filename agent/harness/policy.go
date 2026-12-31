package harness

// 文件职责：定义四档游戏授权、盒子权限域和统一拒绝结果。
// 使用：模型发现和调用共用策略。边界：插件开关只决定可用性，不自动授予写权限。

import (
	a "DysonSphereBox/agent/constant"
	"maps"
	"strings"
)

// GamePermissionStage 职责：描述游戏权限；使用：由可信宿主选择；边界：只约束游戏能力。
type GamePermissionStage string

// 职责：集中定义四档取值；使用：策略和游戏插件；边界：未配置或异常时按只读处理。
const (
	Readonly  GamePermissionStage = "readonly"  // 只读查询和流。
	Approval  GamePermissionStage = "approval"  // 普通动作只能发起审批。
	Auto      GamePermissionStage = "auto"      // 非禁忌动作免确认。
	Forbidden GamePermissionStage = "forbidden" // 允许规则改写。
)

// Valid 职责：校验档位；使用：保存前；边界：不做模糊匹配。
func (s GamePermissionStage) Valid() bool {
	return s == Readonly || s == Approval || s == Auto || s == Forbidden
}

// PolicyEngine 职责：承载完整权限快照；使用：宿主在权限变更后原子更新；边界：高级隐藏优先于普通授权。
type PolicyEngine struct {
	Blocked                                                                   bool // 宿主无法核实权限时，立即撤下所有能力。
	Stage                                                                     GamePermissionStage
	AllowModWrite, AllowBlueprintWrite, AllowMultiplayerWrite, AllowCommunity bool
	RestrictedGroups, HiddenGroups, HiddenTools                               map[string]bool
}

// clone 职责：冻结权限输入；使用：发布快照；边界：异常档位不提高权限。
func (p PolicyEngine) clone() PolicyEngine {
	if !p.Stage.Valid() {
		p.Stage = Readonly
	}
	p.HiddenGroups, p.HiddenTools, p.RestrictedGroups = maps.Clone(p.HiddenGroups), maps.Clone(p.HiddenTools), maps.Clone(p.RestrictedGroups)
	return p
}

// hidden 职责：在发现与执行时隐藏敏感工具；使用：按真名、别名或整组过滤；边界：游戏总组同样生效。
func (p PolicyEngine) hidden(c Capability) bool {
	return p.Blocked || c.Hidden || p.HiddenTools[c.Name] || p.HiddenTools[c.ToolName] || p.HiddenGroups[c.Group] || c.game() && p.HiddenGroups["game"]
}

// game 职责：识别游戏能力；使用：选择权限域；边界：名称不能把盒子操作变为游戏操作。
func (c Capability) game() bool {
	return c.Kind == GameQuery || c.Kind == GameAction || c.Kind == GameStream
}

// requiresForbidden 职责：统一游戏禁忌档判定；使用：游戏能力授权与风险展示共用；边界：调用方先核对游戏类别。
func (c Capability) requiresForbidden() bool {
	return strings.HasPrefix(c.Name, "forbidden.") || c.Provider == "forbidden" || c.RiskLevel == "forbidden"
}

// DisplayRiskLevel 职责：将盒子工具契约与游戏桥风险声明映射为管理页等级。
// 使用：按注册快照逐项投影，分组可据此汇总风险；边界：不参与授权，未声明等级的游戏动作保留未分级状态。
func (c Capability) DisplayRiskLevel() string {
	if c.game() && c.requiresForbidden() {
		return "forbidden"
	}
	switch c.Kind {
	case GameAction:
		// 游戏动作统一带有写入保护标志，具体风险以桥端声明为准。
		switch c.RiskLevel {
		case "low", "medium", "high":
			return c.RiskLevel
		}
	case BoxWrite:
		if c.Destructive {
			return "high"
		}
		return "medium"
	case Coordination:
		return "low"
	case BoxRead, GameQuery, GameStream:
		return "readonly"
	}
	return "unknown"
}

// allows 职责：隔离两套授权；使用：过滤目录并在调用时复核；边界：未知类型、伪造只读域和非法档位拒绝写入。
func (p PolicyEngine) allows(c Capability) bool {
	if c.game() {
		if c.requiresForbidden() && p.Stage != Forbidden {
			return false
		}
		return c.Kind != GameAction || p.Stage == Approval || p.Stage == Auto || p.Stage == Forbidden
	}
	if c.Kind == ContextMemory {
		return c.PluginID == "contextengine" && c.Domain == "context" && c.ForegroundOnly
	}
	if c.Kind == Coordination {
		return c.Domain == "coordination"
	}
	if c.Kind != BoxRead && c.Kind != BoxWrite {
		return false
	}
	switch c.Domain {
	case a.DomainRead:
		return c.Kind == BoxRead
	case a.DomainCommunity:
		return p.AllowCommunity
	case a.DomainMod:
		return p.AllowModWrite
	case a.DomainBlueprint:
		return p.AllowBlueprintWrite
	case a.DomainMultiplayer:
		return p.AllowMultiplayerWrite
	}
	return false
}

// Failure 职责：统一结构化拒绝；使用：最终模型边界编码；边界：未知和隐藏工具没有任何识别字段。
type Failure struct {
	Success bool `json:"success"`
	Error   struct {
		Code             string `json:"code"`
		Message          string `json:"message"`
		ToolDisplayName  string `json:"toolDisplayName,omitempty"`
		GroupDisplayName string `json:"groupDisplayName,omitempty"`
		Retryable        bool   `json:"retryable"`
		Action           string `json:"action"`
	} `json:"error"`
}

// Denied 职责：创建标准权限错误；使用：策略和业务限制；边界：只有已知且非隐藏的普通权限拒绝显示工具名。
func Denied(code string, c Capability) *Failure {
	f := &Failure{}
	f.Error.Code, f.Error.Action = code, a.ToolErrorActionStop
	switch code {
	case a.ToolErrorCodeInvalidArguments:
		f.Error.Message = a.ToolInvalidArgumentsMessage
	case a.ToolErrorCodePermissionDenied:
		f.Error.Message = a.ToolPermissionDeniedMessage
		f.Error.ToolDisplayName, f.Error.GroupDisplayName = c.DisplayName, c.GroupName
	default:
		f.Error.Code, f.Error.Message = a.ToolErrorCodeToolUnavailable, a.ToolUnavailableMessage
	}
	return f
}
