package agent

// 文件职责：维护 Agent 工具注册表、可见性过滤、执行权限判断与公共返回结构。
// 使用：ListTools、ensureHost、PromptBuilder 与权限网关通过这里汇总工具规格。
// 边界：不实现具体业务 Handler，不直接访问数据库或文件系统；隐藏配置与权限判定在同包独立文件维护。

import (
	"context"
	"encoding/json"

	agentConstant "DysonSphereBox/constant/agent"
)

// toolMeta 描述生成器声明的静态工具元数据。
// 职责：承载工具名称、显示名、说明、业务分组、独立提示词、依赖及开发侧隐藏标记。
// 使用：cmd/mcpgen 生成注册代码时构造；边界：不包含 Handler、Schema 或运行期权限状态。
type toolMeta struct {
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

// toolSpec 描述一个内部工具规格。
// 使用：注册表汇总后转换为 MCP ToolSpec；边界：Handler 仍做业务参数校验与资源权限校验，执行权限由统一网关先判定。
type toolSpec struct {
	// Group 职责：标识按需加载分组；使用：会话筛选与分组权限；边界：不直接作为鉴权开关。
	Group string
	// Name 职责：工具名；使用：模型路由；边界：snake_case 唯一。
	Name string
	// DisplayName 职责：工具显示名；使用：提示词、前端列表与权限错误；边界：非空。
	DisplayName string
	// Description 职责：工具说明；使用：模型选择工具与受限摘要；边界：中文描述能力与边界。
	Description string
	// Prompt 职责：工具独立提示词；使用：PromptBuilder 仅对可执行工具发送完整说明；边界：受限和隐藏工具不发送。
	Prompt string
	// Dependencies 职责：声明的依赖工具；使用：网关依赖校验与提示词协作关系；边界：空切片表示无依赖。
	Dependencies []string
	// Hidden 职责：代码级高级隐藏标记；使用：注册和展示前过滤；边界：隐藏工具不暴露给模型或前端。
	Hidden bool
	// Domain 职责：权限域；使用：决定单个工具执行权限；边界：read/community/mod/blueprint/multiplayer。
	Domain string
	// ReadOnly 职责：是否只读；使用：annotations 提示；边界：不决定是否注册，只影响前端与提示。
	ReadOnly bool
	// Destructive 职责：是否破坏性；使用：annotations 提示；边界：仅非只读有效。
	Destructive bool
	// InputSchema 职责：参数 Schema；使用：tools/list 与网关参数校验；边界：Handler 再校验业务约束。
	InputSchema json.RawMessage
	// Handler 职责：执行工具；使用：tools/call；边界：返回可序列化值或错误。
	Handler func(ctx context.Context, args json.RawMessage) (any, error)
}

// allToolSpecs 返回全部工具规格（含受限与代码级隐藏工具）。
// 使用：可见性过滤与权限判定的元数据来源；边界：来自业务函数 @MCP 注释生成的注册表，顺序稳定；调用方不得直接暴露给模型或前端。
func (s *AgentService) allToolSpecs() []toolSpec {
	return s.generatedToolSpecs()
}

// visibleToolSpecs 返回经过高级隐藏过滤后的工具规格。
// 使用：Host 注册、工具目录、前端列表与提示词构建；边界：隐藏工具组下所有工具与单独隐藏工具均被移除，权限关闭不在这里过滤。
func (s *AgentService) visibleToolSpecs() []toolSpec {
	all := s.allToolSpecs()
	snapshot, err := s.loadVisibilitySnapshot()
	if err != nil {
		return nil
	}
	visible := make([]toolSpec, 0, len(all))
	for _, spec := range all {
		if snapshot.isHidden(spec) {
			continue
		}
		visible = append(visible, spec)
	}
	return visible
}

// enabledToolSpecs 返回当前可执行的非隐藏工具规格。
// 使用：状态工具数量与权限回归；边界：同时满足非隐藏、工具组执行权限与工具执行权限；Host 注册仍使用可见工具全集。
func (s *AgentService) enabledToolSpecs() []toolSpec {
	all := s.allToolSpecs()
	snapshot, err := s.loadVisibilitySnapshot()
	if err != nil {
		return nil
	}
	enabled := make([]toolSpec, 0, len(all))
	for _, spec := range all {
		if s.isToolAvailable(spec, snapshot) {
			enabled = append(enabled, spec)
		}
	}
	return enabled
}

// readOnlySpec 构造默认只读域工具规格。
// 使用：只读域工具注册表减少重复字段；边界：仅设置通用元数据，不改变权限域。
func (s *AgentService) readOnlySpec(meta toolMeta, schema json.RawMessage, handler func(ctx context.Context, args json.RawMessage) (any, error)) toolSpec {
	return s.readOnlyDomainSpec(meta, agentConstant.DomainRead, schema, handler)
}

// readOnlyDomainSpec 构造指定权限域的只读工具规格。
// 使用：社区等受开关控制的只读工具由生成器调用；边界：ReadOnly 仅影响 annotations，是否可执行仍由统一权限判断决定。
func (s *AgentService) readOnlyDomainSpec(meta toolMeta, domain string, schema json.RawMessage, handler func(ctx context.Context, args json.RawMessage) (any, error)) toolSpec {
	return toolSpec{
		Name: meta.Name, DisplayName: meta.DisplayName, Description: meta.Description, Group: meta.Group,
		Prompt: meta.Prompt, Dependencies: append([]string(nil), meta.Dependencies...), Hidden: meta.Hidden,
		Domain: domain, ReadOnly: true, InputSchema: schema, Handler: handler,
	}
}

// writeSpec 构造写入工具规格。
// 使用：各域工具文件声明权限域与破坏性提示；边界：可执行性由统一网关按当前配置实时判断。
func (s *AgentService) writeSpec(meta toolMeta, domain string, destructive bool, schema json.RawMessage, handler func(ctx context.Context, args json.RawMessage) (any, error)) toolSpec {
	return toolSpec{
		Name: meta.Name, DisplayName: meta.DisplayName, Description: meta.Description, Group: meta.Group,
		Prompt: meta.Prompt, Dependencies: append([]string(nil), meta.Dependencies...), Hidden: meta.Hidden,
		Domain: domain, ReadOnly: false, Destructive: destructive, InputSchema: schema, Handler: handler,
	}
}
