# 后端与数据

[返回目录](README.md) · [整体架构](architecture.md)

## Wails 服务地图

[`App.bindings()`](../enter.go) 组合 `App` 和 [`service.RegisterServices()`](../service/enter.go)。各领域 `enter.go` 返回服务实例；根注册器还把所需实例交给 `agent.Dependencies`。例如工厂的实际绑定类型是 `factory.Service`，`FactoryService` 是服务组上的字段名。

| 服务组 | 关键类型或方法 | 职责与依赖 |
| --- | --- | --- |
| [`system`](../service/system/enter.go) | `ConfigurationService.SetConfig`、`EnvironmentService.LoadOrInitDysonSphereExe`、`DisplayService`、`TutorialService` | 配置、定位/启动游戏、显示缩放、教程进度；依赖 `core.Configure`、本地路径工具与系统运行时 |
| [`system`](../service/system/) | `AccountService.Login` / `GetSessionState`、`ServerService`、`AnnouncementService`、`NotificationService`、`ChronicleService` | 服务器连通性、账号状态机、公告和通知、星纪快照；主要实现见 [`helper/system`](../helper/system/) |
| [`system`](../service/system/) | `LogService`、`UpdateService.CheckAppUpdate` / `UpdateAppSelf`、`SeedService` | 日志与诊断、应用更新与退出交接、Go 到种子 Worker 的请求桥 |
| [`modDependence`](../service/modDependence/enter.go) | `MarketplaceService`、`InstallerService`、`BepInExService`、`HeadlessService` | Thunderstore 查询及模组安装/更新/卸载、框架维护和 Nebula 开服，见[调用链](game-workflows.md) |
| [`environment`](../service/environment/enter.go) | `EnvironmentManagerService.GetOverview` / `RunInitialSync` / `RecoverInterruptedOperations`、`R2ModmanService` | 客户端资源索引、文件同步及恢复；外部 r2modman Profile 单独管理 |
| [`factory`](../service/factory/enter.go) | `Service.Solve` / `Generate` / `Inspect` / `ReadBlueprintChunk` | 本地量化求解、生成与解析蓝图、进度和预览；依赖 `helper/quant`、`helper/blueprint` 与 `helper/factory` |
| [`multiplayer`](../service/multiplayer/service.go) | `MultiplayerService.Connect` / `CreateRoom` / `JoinRoom` / `GetState` | 联机的意图入口与状态快照；控制平面、对端链路及本地转发独立于无头开服 |
| [`community`](../service/community/community.go) | `CommunityService.Bootstrap` / `Home` / `GetActivity` | 首页、个人概览、活动与工作室入口，聚合远端页面数据，见 [`helper/community`](../helper/community/) |
| [`forum`](../service/forum/forum.go) | `ForumService.Posts` / `PostDetail` / `PublishPost` / `PublishReply` | 论坛帖子、回复、投票、审核、媒体和附件导入；草稿持久化在本机 |
| [`market`](../service/market/) | `MarketService.MarketHome` / `GetResourceDetail` / `PublishResource` / `ImportMod` | 盒子社区资源的发布、分享、互动、审核与导入；通过环境服务接入本地资源库 |
| [`feedback`](../service/feedback/feedback.go) | `FeedbackService` | 星系反馈页面的业务桥接；远端契约在 [`apiDefinition/feedback`](../apiDefinition/feedback/) |
| [`cocreator`](../service/cocreator/) | `CoCreatorService` | 共创与账号治理相关桥接，依赖盒子服务器 |
| [`sponsor`](../service/sponsor/sponsor.go) | `SponsorService` | 赞助核验、建链与订单认领，依赖盒子服务器 |
| [`agent`](../service/agent/service.go) | `AgentService.SendMessage` / `GetSession` / `ListTools` / `CancelSession` | 会话、模型端点、动态系统提示词、统一权限网关与后台任务；可见性/执行权限/提示词分离管理，隐藏配置仅开发/服务端维护 |

图鉴另有 [`service/system/encyclopedia.go`](../service/system/encyclopedia.go) 中的只读 `SearchEncyclopedia`、`GetEncyclopediaEntry`、`SearchEncyclopediaAchievements`：这些是供 AI 等后端调用的包级函数；图鉴页有自己的本地目录读取路径。

## 读写远端数据

- **盒子服务器**：页面 → Wails 服务 → 领域 helper → [`account.ServerRequests()`](../helper/system/account/server_requests.go) → [`core/request.Adapter`](../core/request/adapter.go) → 捕获的 `core.HTTPClient`。[`apiDefinition/boxServer`](../apiDefinition/boxServer/) 与 [`apiDefinition/market`](../apiDefinition/market/) 在启动时加载接口目录。`ApiDesc` 表达接口路径与认证要求；适配器执行请求并按描述与场景使用缓存。
- **账号隔离**：账号凭据由 Go 持有。请求捕获服务器、主体和会话代次，返回时重新核对是否仍属于原会话。[`ConfigurationService.SetConfig`](../service/system/configure.go) 更新 `System/ServerAddress` 时会验证替换客户端，实际地址变化会清理账号会话；空配置使用 [`https://dysonbox.cn:32888`](../constant/system/server.go)。
- **其他来源**：Thunderstore 目录从 Thunderstore 获取；简介翻译经盒子服务器。自更新使用 [`helper/updater`](../helper/updater/) 的发布源、校验与应用流程。联机有专用控制链路与转发层，AI 模型调用通过 [`helper/agent/llm`](../helper/agent/llm/) 发送到配置的端点。
- **分享深链**：`App.ConsumePendingDeepLink` 逐一交付待处理目标；窗体收到 `dsbox://` 冷启动参数或二次启动转交后，前端按目标进入论坛或资源市场再解析分享码。论坛媒体通过 Go 宿主的资产中间件访问。

## 本地数据与事务

[`core.InitDatabase`](../core/database.go) 按可执行文件位置查找 `dyson-sphere-box.db`，仅首次从根目录的嵌入模板 `app.db` 创建。连接池限制为一个连接，使用 DELETE 日志模式；迁移先处理旧模组关联结构，再对 [`model.RegisterModels`](../model/enter.go) 的注册对象执行 `AutoMigrate`。事务中的读写必须沿用传入的 `tx`，避免绕回全局连接。

| 数据组 | 代表结构 | 用途 |
| --- | --- | --- |
| [`model/system`](../model/system/) | `Config`、`TutorialProgress`、`LogEntry` | 配置组/键、按教程版本记录进度、日志索引；旧 `Log` 用于兼容 |
| [`model/modDependence/installed`](../model/modDependence/installed/) | `ModInstalledPackage`、`ModInstalledComponent`、`ModInstalledPackageComponent`、`ModInstalledFile`、`ModInstallTask` | 已提交的包、组件、引用、受管文件与独立的安装任务状态 |
| [`model/environment`](../model/environment/) | `EnvItem`、`EnvSyncedFile`、`EnvSaveIndex`、`EnvOperation`、`r2modman.ProfileSnapshot` | 资源库条目、游戏侧同步证据、真实存档索引、操作恢复和外部 Profile 快照 |
| [`model/forum`](../model/forum/) | `Draft` | 本地论坛草稿 |
| [`model/agent`](../model/agent/) | `Session`、`Message` | AI 会话及消息；活动任务由服务的运行态管理 |

`appData/` 是可执行文件旁的资源库；游戏的实际插件、蓝图、存档根目录由 [`helper/environment`](../helper/environment/) 等分别解析。日志由 [`core/diagnostics`](../core/diagnostics/) 写 JSONL（优先使用可执行文件旁的 `logs/`），[`helper/system/logging`](../helper/system/logging/) 建立 SQLite 查询索引。文件、数据库、任务快照和日志分别描述不同事实；排查写操作时应按关联号对照。

## 异步接口

| 信号 | 消费方式 |
| --- | --- |
| `modDependence:installProgress` | 安装过程推送快照，市场与资源页通过前端 repository 合并；页面重载用 `ListInstallProgressSnapshots` 回读 |
| 社区缓存更新、通知与本地资源复核 | Go 发轻量提示，页面按当前会话作用域重新查询或标记旧视图 |
| `agent:sessionUpdated` | 携带会话 ID，聊天页重新读取 `GetSession` |
| `seed:mcpRequest` | Go 向 WebView 派发本地种子任务，前端通过 `SeedService` 的绑定回传进度和终态 |
| 工厂生成进度 | 生成请求的 `taskId` 与游标用于读回进度和工作流执行事件；详见[生成流程](factory-seed-agent.md) |
