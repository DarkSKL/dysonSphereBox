package service

// 文件职责：汇总各业务领域注册的 Wails 服务实例。
// 使用：桌面启动和绑定生成共用 App.bindings，由它把根对象与 RegisterServices 的结果合并。
// 边界：只负责服务实例注册，不执行业务流程、不访问数据库、不生成前端绑定文件。

import (
	"DysonSphereBox/service/agent"
	"DysonSphereBox/service/cocreator"
	"DysonSphereBox/service/community"
	"DysonSphereBox/service/environment"
	"DysonSphereBox/service/factory"
	"DysonSphereBox/service/feedback"
	"DysonSphereBox/service/forum"
	"DysonSphereBox/service/market"
	"DysonSphereBox/service/modDependence"
	"DysonSphereBox/service/multiplayer"
	"DysonSphereBox/service/seed"
	"DysonSphereBox/service/sponsor"
	"DysonSphereBox/service/system"
	"DysonSphereBox/service/theme"
)

// ServiceGroupApp 是 Wails 绑定服务的全局聚合实例。
// 职责：保存所有领域服务组的单例聚合实例。
// 使用：RegisterServices 读取各领域的服务实例，桌面入口为需要等待数据库的服务设置就绪信号。
// 边界：聚合层不管理请求或页面状态，各服务自行维护运行时依赖。
var ServiceGroupApp = new(ServiceGroup)

// ServiceGroup 聚合各业务域暴露给前端调用的服务。
// 职责：为各领域服务组提供统一的注册入口。
// 使用：RegisterServices 按声明的注册顺序收集各组返回的绑定对象。
// 边界：这里只组合服务组，不放业务流程或 helper 函数。
type ServiceGroup struct {
	// SeedServiceGroup 职责：注册原生种子服务。使用：页面与 Agent 共用。边界：注册时不启动任务。
	SeedServiceGroup seed.ServiceGroup
	// MarketServiceGroup 职责：聚合资源市场；使用：注册桌面绑定；边界：启动时不联网。
	MarketServiceGroup market.ServiceGroup
	// FactoryServiceGroup 职责：聚合本地量化与蓝图服务；使用：根注册器；边界：不在启动时执行计算或读写。
	FactoryServiceGroup factory.ServiceGroup
	// SystemServiceGroup 职责：聚合系统领域 Wails 服务；使用：RegisterServices 收集环境、配置、更新和日志服务；边界：不执行系统服务方法。
	SystemServiceGroup system.ServiceGroup
	// ModDependenceServiceGroup 职责：聚合 Mod 依赖领域 Wails 服务；使用：RegisterServices 收集 BepInEx、开服、安装器和市场服务；边界：不执行 Mod 业务流程。
	ModDependenceServiceGroup modDependence.ServiceGroup
	// EnvironmentServiceGroup 职责：聚合环境管理领域 Wails 服务；使用：RegisterServices 收集本地资源库扫描和目录入口服务；边界：不执行环境扫描。
	EnvironmentServiceGroup environment.ServiceGroup
	// MultiplayerServiceGroup 职责：聚合联机领域 Wails 服务；使用：RegisterServices 收集联机意图服务；边界：不建立控制链路。
	MultiplayerServiceGroup multiplayer.ServiceGroup
	// FeedbackServiceGroup 职责：聚合星系页面的桥接服务；使用：根注册器；边界：注册时不访问服务器。
	FeedbackServiceGroup feedback.ServiceGroup
	// ForumServiceGroup 职责：聚合社区论坛的桥接与资源导入服务；使用：根注册器；边界：注册时不访问服务器。
	ForumServiceGroup forum.ServiceGroup
	// CoCreatorServiceGroup 职责：聚合共创及账号治理桥接；使用：根注册器；边界：注册时不访问服务器。
	CoCreatorServiceGroup cocreator.ServiceGroup
	// CommunityServiceGroup 职责：聚合社区首页轮播桥接服务；使用：根注册器；边界：注册时不访问服务器。
	CommunityServiceGroup community.ServiceGroup
	// SponsorServiceGroup 职责：聚合赞助核验、建链与订单认领桥接服务；使用：根注册器；边界：注册时不访问服务器。
	SponsorServiceGroup sponsor.ServiceGroup
	// ThemeServiceGroup 职责：聚合个人主题能力；使用：主窗口和设计器；边界：注册时不接触任何作品。
	ThemeServiceGroup theme.ServiceGroup
	// AgentServiceGroup 职责：聚合主控服务；使用：注入共用业务实例；边界：注册时不访问数据库或挂载插件。
	AgentServiceGroup agent.ServiceGroup
}

// RegisterServices 返回需要绑定到 Wails 的全部服务实例。
// 职责：聚合所有领域服务实例并提供给 Wails 绑定。
// 使用：新增服务领域或服务结构体后，必须在对应 enter.go 中注册并经由这里聚合。
// 边界：不初始化数据库，不执行服务方法，不记录业务日志。
func RegisterServices() []interface{} {
	services := make([]interface{}, 0)
	services = append(services,
		ServiceGroupApp.SystemServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.ModDependenceServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.EnvironmentServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.MultiplayerServiceGroup.RegisterServices()...)

	services = append(services, ServiceGroupApp.SeedServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.FactoryServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.FeedbackServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.ForumServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.MarketServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.CoCreatorServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.CommunityServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.SponsorServiceGroup.RegisterServices()...)
	services = append(services, ServiceGroupApp.ThemeServiceGroup.RegisterServices()...)
	// 说明：AI 助手复用 Wails 绑定的同一批业务服务实例，保持 plan 快照与生成状态一致。
	ServiceGroupApp.AgentServiceGroup.AgentService.Deps = agent.Dependencies{
		Factory:           &ServiceGroupApp.FactoryServiceGroup.FactoryService,
		Marketplace:       &ServiceGroupApp.ModDependenceServiceGroup.MarketplaceService,
		Installer:         &ServiceGroupApp.ModDependenceServiceGroup.InstallerService,
		Headless:          &ServiceGroupApp.ModDependenceServiceGroup.HeadlessService,
		BepInEx:           &ServiceGroupApp.ModDependenceServiceGroup.BepInExService,
		Environment:       &ServiceGroupApp.EnvironmentServiceGroup.EnvironmentManagerService,
		Multiplayer:       &ServiceGroupApp.MultiplayerServiceGroup.MultiplayerService,
		Logs:              &ServiceGroupApp.SystemServiceGroup.LogService,
		SystemEnvironment: &ServiceGroupApp.SystemServiceGroup.EnvironmentService,
		Forum:             &ServiceGroupApp.ForumServiceGroup.ForumService,
		Market:            &ServiceGroupApp.MarketServiceGroup.MarketService,
		Seed:              &ServiceGroupApp.SeedServiceGroup.SeedService,
	}
	services = append(services, ServiceGroupApp.AgentServiceGroup.RegisterServices()...)
	return services
}
