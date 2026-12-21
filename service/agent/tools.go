package agent

// 文件职责：维护 Agent 工具注册表、权限过滤与公共返回结构。
// 使用：ListTools、ensureHost 与各域工具文件通过这里汇总工具规格。
// 边界：不实现具体业务 Handler，不直接访问数据库或文件系统。

import (
	"context"
	"encoding/json"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/helper/agent/llm"
)

// toolSpec 描述一个内部工具规格。
// 使用：注册表汇总后转换为 MCP ToolSpec；边界：Handler 仍须做业务参数校验与权限二次校验。
type toolSpec struct {
	// Name 职责：工具名；使用：模型路由；边界：snake_case 唯一。
	Name string
	// Description 职责：工具说明；使用：模型选择工具；边界：中文描述能力与边界。
	Description string
	// Domain 职责：权限域；使用：决定是否需要写入开关；边界：read/mod/blueprint/multiplayer。
	Domain string
	// ReadOnly 职责：是否只读；使用：注册时始终启用；边界：仅提示。
	ReadOnly bool
	// Destructive 职责：是否破坏性；使用：annotations 提示；边界：仅非只读有效。
	Destructive bool
	// InputSchema 职责：参数 Schema；使用：tools/list；边界：Handler 再校验。
	InputSchema json.RawMessage
	// Handler 职责：执行工具；使用：tools/call；边界：返回可序列化值或错误。
	Handler func(ctx context.Context, args json.RawMessage) (any, error)
}

// allToolSpecs 返回全部工具规格（含未授权写入工具）。
// 使用：ListTools 展示启用状态、ensureHost 过滤注册；边界：顺序稳定，便于前端展示。
func (s *AgentService) allToolSpecs() []toolSpec {
	specs := make([]toolSpec, 0, 40)
	specs = append(specs, s.environmentToolSpecs()...)
	specs = append(specs, s.modToolSpecs()...)
	specs = append(specs, s.blueprintToolSpecs()...)
	specs = append(specs, s.multiplayerToolSpecs()...)
	return specs
}

// enabledToolSpecs 返回当前权限下允许注册的工具规格。
// 使用：ensureHost 构建 MCP Server；边界：写入工具在开关关闭时完全不注册。
func (s *AgentService) enabledToolSpecs() []toolSpec {
	all := s.allToolSpecs()
	enabled := make([]toolSpec, 0, len(all))
	for _, spec := range all {
		if spec.ReadOnly || s.allowDomain(spec.Domain) {
			enabled = append(enabled, spec)
		}
	}
	return enabled
}

// llmToolsFromSpecs 将工具规格转换为 LLM 工具定义。
// 使用：未建立 Host 时的降级场景与测试；边界：不执行工具。
func (s *AgentService) llmToolsFromSpecs(specs []toolSpec) []llm.ToolDef {
	definitions := make([]llm.ToolDef, 0, len(specs))
	for _, spec := range specs {
		definitions = append(definitions, llm.ToolDef{Name: spec.Name, Description: spec.Description, Parameters: spec.InputSchema})
	}
	return definitions
}

// readOnlySpec 构造只读工具规格。
// 使用：各域工具文件减少重复字段；边界：只设置通用元数据。
func (s *AgentService) readOnlySpec(name, description string, schema json.RawMessage, handler func(ctx context.Context, args json.RawMessage) (any, error)) toolSpec {
	return toolSpec{Name: name, Description: description, Domain: agentConstant.DomainRead, ReadOnly: true, InputSchema: schema, Handler: handler}
}

// writeSpec 构造写入工具规格。
// 使用：各域工具文件声明权限域与破坏性提示；边界：是否注册由 enabledToolSpecs 决定。
func (s *AgentService) writeSpec(name, description, domain string, destructive bool, schema json.RawMessage, handler func(ctx context.Context, args json.RawMessage) (any, error)) toolSpec {
	return toolSpec{Name: name, Description: description, Domain: domain, ReadOnly: false, Destructive: destructive, InputSchema: schema, Handler: handler}
}
