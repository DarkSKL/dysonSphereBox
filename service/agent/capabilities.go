package agent

// 文件职责：把同一注册版本投影为配置、审计和模型目录。
// 使用：每轮重新筛选可见 Schema。边界：高级隐藏、插件关闭和用户禁用项不会出现在发现结果。

import (
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
	game "DysonSphereBox/agent/plugins/gamebridge"
	boxtools "DysonSphereBox/agent/tools"
	"DysonSphereBox/core"
)

// capabilityView 职责：校准最新授权并获取完整视图；使用：模型准备与页面回读；边界：读取失败不复用旧目录。
func (s *AgentService) capabilityView(session ...string) (harness.View, error) {
	view := func(rt *harness.Runtime) harness.View {
		if len(session) > 0 {
			return rt.ViewFor(session[0])
		}
		return rt.View()
	}
	if core.GLOBAL.DB == nil && s.kernel.Load() == nil {
		h, err := s.mountHarness()
		if err != nil {
			return harness.View{}, err
		}
		defer h.close()
		return view(h.rt), nil
	}
	rt, err := s.ensureHarness()
	if err == nil {
		err = s.refreshPolicy(rt)
	}
	if err != nil {
		return harness.View{}, err
	}
	return view(rt), nil
}

// specsFor 职责：生成无处理函数的工具说明；使用：提示、历史及审计；边界：仅管理页能重新开启停用项。
func (*AgentService) specsFor(v harness.View, executable bool) []boxtools.ToolSpec {
	var result []boxtools.ToolSpec
	for _, c := range v.Capabilities {
		if !v.Exposed(c) || executable && !v.Enabled[c.Name] {
			continue
		}
		result = append(result, boxtools.ToolSpec{ToolMeta: boxtools.ToolMeta{Name: c.ToolName, DisplayName: c.DisplayName, Description: c.Description, Group: c.Group, Prompt: c.Prompt, Dependencies: c.Dependencies}, Domain: c.Domain, ReadOnly: c.ReadOnly, Destructive: c.Destructive, InputSchema: c.InputSchema})
	}
	return result
}

// currentToolDefs 职责：读取当前已授权的模型定义；使用：load_tools 筛选前；边界：无效配置返回空清单。
func (s *AgentService) currentToolDefs(session ...string) []llm.ToolDef {
	id := ""
	if len(session) > 0 {
		id = session[0]
	}
	view, err := s.capabilityView(id)
	if err != nil {
		return nil
	}
	return s.modelTools(view)
}

// modelTools 职责：将可用契约投影到现有 LLM 类型；使用：逐轮渐进发现；边界：不携带未授权能力提示。
func (*AgentService) modelTools(v harness.View) []llm.ToolDef {
	return projectTools(v, nil)
}

// projectTools 职责：按最终选集生成说明；使用：复核后；边界：组规则只在首个入选项展开。
func projectTools(v harness.View, selected map[string]bool) []llm.ToolDef {
	var tools []llm.ToolDef
	knowledge := game.NewKnowledge(v)
	shown := map[[2]string]bool{}
	for _, c := range v.Capabilities {
		if !v.Enabled[c.Name] || selected != nil && !selected[c.Name] {
			continue
		}
		description := c.Description
		if c.PluginID == game.ID && c.Name != game.SkillTool {
			key := [2]string{c.Provider, c.Group}
			description = knowledge.Projection(c, !shown[key])
			shown[key] = true
		} else if c.Kind == harness.GameAction {
			description += "。副作用：" + c.Effect
		}
		tools = append(tools, llm.ToolDef{Name: c.ToolName, Group: c.Group, Description: description, Parameters: c.InputSchema})
	}
	return tools
}

// ListTools 职责：提供当前工具说明和授权结果；使用：主控面板；边界：同一版本内区分业务权限受限和已停用。
func (s *AgentService) ListTools() ([]ToolInfoDTO, error) {
	view, err := s.capabilityView()
	if err != nil {
		return nil, err
	}
	result := make([]ToolInfoDTO, 0, len(view.Capabilities))
	for _, c := range view.Capabilities {
		if !view.Exposed(c) {
			continue
		}
		if c.PluginID == game.ID && c.Name != game.SkillTool && !view.Enabled[c.Name] {
			c.DisplayName = c.Name
		}
		key := "disabled"
		if view.Enabled[c.Name] {
			key = "enabled"
		} else if !s.groupPermissionEnabled(c.Group) {
			key = "group_disabled"
		}
		result = append(result, ToolInfoDTO{Name: c.ToolName, DisplayName: c.DisplayName, Description: c.Description, Group: c.Group, GroupName: c.GroupName, Domain: c.Domain, ReadOnly: c.ReadOnly, Destructive: c.Destructive, Enabled: view.Enabled[c.Name], PermissionKey: key})
	}
	return result, nil
}

// enabledToolSpecs 职责：从统一注册表获取当前有效工具；使用：状态摘要和工具回归；边界：不提供绕过授权的 Handler。
func (s *AgentService) enabledToolSpecs() []boxtools.ToolSpec {
	view, err := s.capabilityView()
	if err != nil {
		return nil
	}
	return s.specsFor(view, true)
}
