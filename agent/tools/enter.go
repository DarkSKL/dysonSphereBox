package tools

// 文件职责：统一装配各领域的盒子工具。使用：由服务宿主提供依赖。边界：只注册进程内能力，不承担会话生命周期。

import (
	"context"
	"errors"
	"strings"

	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/tasks"
	"DysonSphereBox/agent/tools/blueprint"
	"DysonSphereBox/agent/tools/community"
	"DysonSphereBox/agent/tools/encyclopedia"
	"DysonSphereBox/agent/tools/environment"
	"DysonSphereBox/agent/tools/mod"
	"DysonSphereBox/agent/tools/multiplayer"
	"DysonSphereBox/agent/tools/seed"
	"DysonSphereBox/agent/tools/system"
	environmentService "DysonSphereBox/service/environment"
	"DysonSphereBox/service/factory"
	"DysonSphereBox/service/forum"
	"DysonSphereBox/service/market"
	"DysonSphereBox/service/modDependence"
	multiplayerService "DysonSphereBox/service/multiplayer"
	seedService "DysonSphereBox/service/seed"
	systemService "DysonSphereBox/service/system"
)

// Dependencies 职责：注入业务实例和少量会话回调。使用：由主控按应用实例构造。边界：不引用主控包，不持有会话锁。
type Dependencies struct {
	Factory           *factory.Service                              // Factory 借用工作台服务，共享量化计划和生成状态。
	Environment       *environmentService.EnvironmentManagerService // Environment 使用已注册的资源库服务处理条目和操作记录。
	Marketplace       *modDependence.MarketplaceService             // Marketplace 解析和检索市场包，不接管安装事务。
	Installer         *modDependence.InstallerService               // Installer 提交、取消或查回原安装器的事务。
	Headless          *modDependence.HeadlessService                // Headless 使用既有无头服配置和进程管理。
	BepInEx           *modDependence.BepInExService                 // BepInEx 通过框架服务校验及维护安装状态。
	Multiplayer       *multiplayerService.MultiplayerService        // Multiplayer 操作当前控制链路及房间，复用登录态。
	Logs              *systemService.LogService                     // Logs 只读日志索引和采集健康摘要。
	SystemEnvironment *systemService.EnvironmentService             // SystemEnvironment 通过系统服务启动已配置的游戏。
	Forum             *forum.ForumService                           // Forum 由论坛服务核验账号并处理帖子与回复。
	Market            *market.MarketService                         // Market 只读社区资源列表，身份由服务端核验。
	Seed              *seedService.Service                          // Seed 借用原生种子服务，不使用桌面扫描槽。
	RequireDomain     func(string) error                            // 每次写入从宿主复核权限。
	ToolCount         func() int                                    // 延迟读取当前可执行数，避免在挂载时递归初始化。
	BlueprintHost     blueprint.Host                                // BlueprintHost 主控持有计划缓存和异步生成任务。
	SeedHost          seed.Host                                     // SeedHost 主控持有种子任务及取消信号。
}

// Registry 职责：按域分配最小依赖。使用：Specs 返回编译期强绑定规格，Capabilities 用于注册。边界：不缓存授权结果。
type Registry struct {
	deps         Dependencies
	encyclopedia encyclopedia.Tools
	system       system.Tools
	environment  environment.Tools
	mod          mod.Tools
	multiplayer  multiplayer.Tools
	community    community.Tools
	blueprint    blueprint.Tools
	seed         seed.Tools
}

// New 职责：创建无副作用的工具注册表。使用：盒子插件挂载时注入。边界：未提供权限回调时拒绝所有写入，创建时不访问业务系统。
func New(d Dependencies) *Registry {
	guard := func(domain string) func() error {
		return func() error {
			if d.RequireDomain == nil {
				return errors.New("未配置工具授权")
			}
			return d.RequireDomain(domain)
		}
	}
	return &Registry{
		deps:         d,
		encyclopedia: encyclopedia.Tools{Factory: d.Factory},
		system:       system.Tools{Logs: d.Logs, SystemEnvironment: d.SystemEnvironment, Environment: d.Environment, Headless: d.Headless, ToolCount: d.ToolCount, Write: guard(agentConstant.DomainMod)},
		environment:  environment.Tools{Environment: d.Environment},
		mod:          mod.Tools{Marketplace: d.Marketplace, Installer: d.Installer, Environment: d.Environment, Headless: d.Headless, BepInEx: d.BepInEx, Write: guard(agentConstant.DomainMod)},
		multiplayer:  multiplayer.Tools{Multiplayer: d.Multiplayer, Write: guard(agentConstant.DomainMultiplayer)},
		community:    community.Tools{Forum: d.Forum, Market: d.Market, Write: guard(agentConstant.DomainCommunity)},
		blueprint:    blueprint.Tools{Factory: d.Factory, Environment: d.Environment, Write: guard(agentConstant.DomainBlueprint), Host: d.BlueprintHost},
		seed:         seed.Tools{Seed: d.Seed, Host: d.SeedHost},
	}
}

// Capabilities 职责：投影静态规格到 Harness。使用：盒子插件按需装配。边界：只传递可信调用身份，不建立额外会话或 RPC 链路。
func (s *Registry) Capabilities() []harness.Capability {
	specs := s.Specs()
	caps := make([]harness.Capability, 0, len(specs))
	for _, spec := range specs {
		kind := harness.BoxWrite
		if spec.ReadOnly {
			kind = harness.BoxRead
		}
		caps = append(caps, harness.Capability{
			ForegroundOnly: strings.HasPrefix(spec.Name, "start_") || strings.HasPrefix(spec.Name, "cancel_"),
			Name:           spec.Name, DisplayName: DisplayName(spec), Description: spec.Description, Group: spec.Group, GroupName: GroupDisplayName(spec.Group),
			Domain: spec.Domain, Kind: kind, Provider: "box", Major: 1, ReadOnly: spec.ReadOnly, Destructive: spec.Destructive, Hidden: spec.Hidden,
			Prompt: spec.Prompt, Dependencies: spec.Dependencies, InputSchema: spec.InputSchema,
			Handler: func(ctx context.Context, req harness.InvokeRequest) (any, error) {
				ctx = tasks.WithAgentSessionID(ctx, req.SessionID)
				ctx = tasks.WithAgentGroupID(ctx, req.GroupID)
				return spec.Handler(tasks.WithAgentToolName(ctx, spec.Name), req.Arguments)
			},
		})
	}
	return caps
}
