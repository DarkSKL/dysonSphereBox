package agent

// 文件职责：组合盒子工具的最小宿主依赖。使用：只经插件装配入口注入能力加载器。边界：不在服务中注册单个工具，业务服务继续复用 Wails 实例。

import (
	"errors"

	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/tools"
	"DysonSphereBox/agent/tools/blueprint"
	seedtools "DysonSphereBox/agent/tools/seed"
)

// boxTools 职责：装配同一组业务服务和会话回调。使用：首次挂载、重启和规格校验。边界：不读取数据库或提前计算可见能力。
func (s *AgentService) boxTools() *tools.Registry {
	d := s.Deps
	return tools.New(tools.Dependencies{
		Factory: d.Factory, Environment: d.Environment, Installer: d.Installer, Marketplace: d.Marketplace,
		BepInEx: d.BepInEx, Headless: d.Headless, Multiplayer: d.Multiplayer, Logs: d.Logs,
		SystemEnvironment: d.SystemEnvironment, Forum: d.Forum, Market: d.Market, Seed: d.Seed,
		RequireDomain: s.requireDomain, ToolCount: func() int { return len(s.enabledToolSpecs()) },
		BlueprintHost: blueprint.Host{Remember: s.rememberPlan, Lookup: s.cachedPlan, Start: s.startBlueprintTask, Get: s.blueprintJob, Cancel: s.cancelBlueprintJob, Save: s.saveBlueprintJob},
		SeedHost:      seedtools.Host{Start: s.startSeedTask, Get: s.getSeedTask, Cancel: s.cancelSeedTask},
	})
}

// loadBoxSpecs 职责：为盒子插件加载能力。使用：统一装配入口。边界：本方法不执行工具。
func (s *AgentService) loadBoxSpecs() []harness.Capability { return s.boxTools().Capabilities() }

// requireDomain 职责：在内核授权后再次检查实际配置。使用：写入工具守卫。边界：未知域与未授权域均拒绝，不沿用游戏权限。
func (s *AgentService) requireDomain(domain string) error {
	if s.allowDomain(domain) {
		return nil
	}
	switch domain {
	case agentConstant.DomainCommunity:
		return errors.New("社区工具未启用")
	case agentConstant.DomainMod:
		return errors.New("Mod 写入工具未启用")
	case agentConstant.DomainBlueprint:
		return errors.New("蓝图写入工具未启用")
	case agentConstant.DomainMultiplayer:
		return errors.New("联机写入工具未启用")
	default:
		return errors.New("工具权限未启用")
	}
}
