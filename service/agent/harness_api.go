package agent

// 文件职责：向主控设置提供插件、工具组、单能力开关和游戏档位。
// 使用：Wails 只接受已知标识与枚举。边界：不返回 Handler、隐藏配置和游戏编号。

import (
	a "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/harness"
	boxtools "DysonSphereBox/agent/tools"
	"encoding/json"
	"errors"
	"sort"
	"strings"
)

// HarnessStateDTO 职责：提供单版本管理视图；使用：设置面板按事件刷新；边界：不携带大体积 Schema。
type HarnessStateDTO struct {
	RegistryVersion     uint64          `json:"registryVersion"`     // 内存注册版本。
	GamePermissionStage string          `json:"gamePermissionStage"` // 当前有效权限。
	Plugins             []PluginDTO     `json:"plugins"`             // 已装配插件。
	Groups              []ToolGroupDTO  `json:"groups"`              // 高级隐藏组已排除。
	Capabilities        []CapabilityDTO `json:"capabilities"`        // 供单项管理。
	CapabilityCount     int             `json:"capabilityCount"`     // 开关启用的能力总数。
	AvailableCount      int             `json:"availableCount"`      // 同时满足权限与依赖的能力数。
	Error               string          `json:"error,omitempty"`     // 初始化失败原因。
}

// PluginDTO 职责：展示已注册插件；使用：按 ID 切换；边界：启用不代表已连接。
type PluginDTO struct {
	Unavailable bool   `json:"unavailable,omitempty"` // 可选挂载失败，允许手动重试。
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Enabled     bool   `json:"enabled"`
}

// ToolGroupDTO 职责：展示独立工具组；使用：按组切换；边界：计数不含高级隐藏项。
type ToolGroupDTO struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	PluginID string `json:"pluginId"`
	Enabled  bool   `json:"enabled"`
	Count    int    `json:"count"`
}

// CapabilityDTO 职责：区分本项开关与最终可执行性；使用：单工具设置；边界：模型名称不能作为授权凭据。
type CapabilityDTO struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	ToolName    string `json:"toolName"`
	Group       string `json:"group"`
	PluginID    string `json:"pluginId"`
	Enabled     bool   `json:"enabled"`
	Available   bool   `json:"available"`
	// RiskLevel 职责：提供单项展示等级；使用：工具标签与分组风险汇总；边界：不代表已授权或当前可用。
	RiskLevel string `json:"riskLevel"`
}

// GetHarnessState 职责：获取同一版本的管理状态；使用：主控设置；边界：配置无效时返回错误摘要。
func (s *AgentService) GetHarnessState() HarnessStateDTO {
	rt, err := s.ensureHarness()
	if err == nil {
		err = s.refreshPolicy(rt)
	}
	if err != nil {
		return HarnessStateDTO{Error: err.Error()}
	}
	return s.kernel.Load().state(rt.View())
}

// state 职责：投影开关与实际可用数量；使用：单次管理快照；边界：展示不可用项以允许重新启用。
func (h *agentHarness) state(v harness.View) HarnessStateDTO {
	state := HarnessStateDTO{RegistryVersion: v.Version, GamePermissionStage: string(v.Stage), Groups: []ToolGroupDTO{}, Capabilities: []CapabilityDTO{}}
	for _, p := range h.plugins {
		meta := p.Manifest()
		state.Plugins = append(state.Plugins, PluginDTO{Unavailable: h.rt.MountFailed(meta.ID), ID: meta.ID, Name: meta.Name, Description: meta.Description, Category: meta.Category, Enabled: v.Switches.Plugins[meta.ID]})
	}
	groups := map[string]*ToolGroupDTO{}
	for _, c := range v.Capabilities {
		if groups[c.Group] == nil {
			enabled, set := v.Switches.Groups[c.Group]
			groups[c.Group] = &ToolGroupDTO{ID: c.Group, Name: boxtools.GroupDisplayName(c.Group), PluginID: c.PluginID, Enabled: !set || enabled}
		}
		groups[c.Group].Count++
		enabled, set := v.Switches.Capabilities[c.Name]
		state.Capabilities = append(state.Capabilities, CapabilityDTO{
			Name: c.Name, DisplayName: c.DisplayName, PluginID: c.PluginID, ToolName: c.ToolName, Group: c.Group,
			Enabled: !set || enabled, Available: v.Enabled[c.Name], RiskLevel: c.DisplayRiskLevel(),
		})
		if v.Exposed(c) {
			state.CapabilityCount++
		}
		if v.Enabled[c.Name] {
			state.AvailableCount++
		}
	}
	for _, group := range groups {
		state.Groups = append(state.Groups, *group)
	}
	sort.Slice(state.Groups, func(i, j int) bool { return state.Groups[i].ID < state.Groups[j].ID })
	return state
}

// SetPluginEnabled 职责：持久化并切换插件；使用：主控设置；边界：只操作已注册标识。
func (s *AgentService) SetPluginEnabled(pluginID string, enabled bool) (HarnessStateDTO, error) {
	return s.setSwitch("plugin", pluginID, enabled)
}

// SetToolGroupEnabled 职责：切换工具组；使用：按组控制发现和执行；边界：不授予业务域权限。
func (s *AgentService) SetToolGroupEnabled(group string, enabled bool) (HarnessStateDTO, error) {
	return s.setSwitch("group", group, enabled)
}

// SetCapabilityEnabled 职责：切换真实能力；使用：按完整名称设置；边界：隐藏与未知工具返回相同错误。
func (s *AgentService) SetCapabilityEnabled(name string, enabled bool) (HarnessStateDTO, error) {
	return s.setSwitch("capability", name, enabled)
}

// setSwitch 职责：串行化配置意图并撤销在途任务；使用：三种开关共用；边界：存储或挂载失败不发布成功结果。
func (s *AgentService) setSwitch(kind, id string, on bool) (HarnessStateDTO, error) {
	var zero HarnessStateDTO
	if !s.configBusy.CompareAndSwap(false, true) {
		return zero, errors.New("主控设置正在更新")
	}
	defer s.configBusy.Store(false)
	rt, err := s.ensureHarness()
	if err != nil {
		return zero, err
	}
	if err = s.refreshPolicy(rt); err != nil {
		return zero, err
	}
	v := rt.View()
	// 用户保存的原始期望独立于可选插件实际挂载值。
	previous, _ := json.Marshal(v.Switches)
	var apply func() error
	switch kind {
	case "plugin":
		for _, p := range s.kernel.Load().plugins {
			if p.Manifest().ID == id {
				v.Switches.Plugins[id] = on
				apply = func() error { return rt.SetPluginEnabled(id, on) }
			}
		}
	case "group", "capability":
		for _, c := range v.Capabilities {
			if kind == "group" && c.Group == id {
				v.Switches.Groups[id] = on
				apply = func() error { rt.SetGroupEnabled(id, on); return nil }
				break
			}
			if kind == "capability" && (c.Name == id || c.ToolName == id) {
				v.Switches.Capabilities[c.Name] = on
				apply = func() error { rt.SetCapabilityEnabled(c.Name, on); return nil }
				break
			}
		}
	}
	if apply == nil {
		return zero, errors.New(a.ToolUnavailableMessage)
	}
	raw, err := json.Marshal(v.Switches)
	if err != nil {
		return zero, err
	}
	unit := s.configUnit(a.ConfigKeyHarnessPlugins)
	if err = unit.Set(string(raw)); err != nil {
		return zero, err
	}
	if err = apply(); err != nil {
		return zero, errors.Join(err, unit.Set(string(previous)))
	}
	s.permissionVersion.Add(1)
	s.contextLifecycle("revoke", "")
	s.clearPromptCache()
	s.cancelUnauthorizedAsyncTasks()
	s.revokeStaleProposals(rt)
	return s.kernel.Load().state(rt.View()), nil
}

// resolveStage 职责：兼容历史开关；使用：读取配置时；边界：只有缺少档位且旧开关开启才回退审批。
func (*AgentService) resolveStage(raw string, legacy bool) harness.GamePermissionStage {
	stage := harness.GamePermissionStage(strings.TrimSpace(raw))
	if stage.Valid() {
		return stage
	}
	if stage == "" && legacy {
		return harness.Approval
	}
	return harness.Readonly
}

// gameStage 职责：读取有效游戏档位；使用：设置展示；边界：配置异常回退只读。
func (s *AgentService) gameStage() harness.GamePermissionStage {
	return s.resolveStage(s.readConfig(a.ConfigKeyGamePermissionStage), s.readBoolConfig(a.ConfigKeyAllowGameWrite))
}

// requestedStage 职责：校验保存请求；使用：旧设置客户端省略时保留原档；边界：未知非空值拒绝保存。
func (s *AgentService) requestedStage(raw string) (harness.GamePermissionStage, error) {
	if raw == "" {
		return s.gameStage(), nil
	}
	stage := harness.GamePermissionStage(raw)
	if !stage.Valid() {
		return "", errors.New("无效的游戏权限档位")
	}
	return stage, nil
}

// SetGamePermissionStage 职责：立即切换游戏权限；使用：主控和悬浮视图；边界：不改变任一盒子权限域。
func (s *AgentService) SetGamePermissionStage(stage string) error {
	if !harness.GamePermissionStage(stage).Valid() {
		return errors.New("无效的游戏权限档位")
	}
	if !s.configBusy.CompareAndSwap(false, true) {
		return errors.New("主控设置正在更新")
	}
	defer s.configBusy.Store(false)
	if _, err := s.ensureHarness(); err != nil {
		return err
	}
	if err := s.configUnit(a.ConfigKeyGamePermissionStage).Set(stage); err != nil {
		return err
	}
	s.permissionVersion.Add(1)
	s.clearPromptCache()
	s.policyChanged()
	return nil
}
