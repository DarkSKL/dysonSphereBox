# 后端与数据

[返回目录](README.md) · [整体架构](architecture.md)

## Wails 服务地图

[`App.bindings()`](../enter.go) 组合 `App` 和 [`service.RegisterServices()`](../service/enter.go)。各领域 `enter.go` 返回服务实例；根注册器还把所需实例交给 `agent.Dependencies`。例如工厂的实际绑定类型是 `factory.Service`，`FactoryService` 是服务组上的字段名。

| 服务组 | 关键类型或方法 | 职责与依赖 |
| --- | --- | --- |
| [`system`](../service/system/enter.go) | `ConfigurationService.SetConfig`、`EnvironmentService.LoadOrInitDysonSphereExe`、`DisplayService`、`TutorialService` | 配置、定位/启动游戏、显示缩放、教程进度；依赖 `core.Configure`、本地路径工具与系统运行时 |
| [`system`](../service/system/) | `AccountService.Login` / `GetSessionState`、`ServerService`、`AnnouncementService`、`NotificationService`、`ChronicleService` | 服务器连通性、账号状态机、公告和通知、星纪快照；主要实现见 [`helper/system`](../helper/system/) |
| [`system`](../service/system/) | `LogService`、`UpdateService.CheckAppUpdate` / `UpdateAppSelf` | 日志与诊断、应用更新与退出交接 |
| [游戏桥](../service/system/game_bridge.go) | `GameBridgeService.GetStatus` / `ListCapabilities` / `Reconnect` | 共用应用级单例，按需查看快照与动态目录并发起复检。动作须通过主控网关 |
| [地图种子](../service/seed/enter.go) | `seed.Service.GenerateGalaxy` / `FilterGalaxy` / `StartSearch` / `GetSearchState` | 原生生成、筛选、档案与扫描进度 |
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

主控的 [Harness 接口](../service/agent/harness_api.go) 管理插件、工具组、单能力和游戏权限。[动作接口](../service/agent/game_actions.go) 负责按玩家身份审批、拒绝、查回及急停。主窗和外窗均经相同的服务方法检查授权与会话。[规划接口](../service/agent/planning.go) 管理当前聊天的目标、黑板与后台生命周期。详见[游戏自动化](game-automation-design.md)。

图鉴另有 [`service/system/encyclopedia.go`](../service/system/encyclopedia.go) 中的只读 `SearchEncyclopedia`、`GetEncyclopediaEntry`、`SearchEncyclopediaAchievements`：这些是供 AI 等后端调用的包级函数；图鉴页有自己的本地目录读取路径。

## 读写远端数据

- **盒子服务器**：页面 → Wails 服务 → 领域 helper → [`account.ServerRequests()`](../helper/system/account/server_requests.go) → [`core/request.Adapter`](../core/request/adapter.go) → 捕获的 `core.HTTPClient`。[`apiDefinition/boxServer`](../apiDefinition/boxServer/) 与 [`apiDefinition/market`](../apiDefinition/market/) 在启动时加载接口目录。`ApiDesc` 表达接口路径与认证要求；适配器执行请求并按描述与场景使用缓存。
- **账号隔离**：账号凭据由 Go 持有。请求捕获服务器、主体和会话代次，返回时重新核对是否仍属于原会话。[`ConfigurationService.SetConfig`](../service/system/configure.go) 更新 `System/ServerAddress` 时会验证替换客户端，实际地址变化会清理账号会话；空配置使用 [`https://dysonbox.cn:32888`](../constant/system/server.go)。
- **其他来源**：Thunderstore 目录从 Thunderstore 获取；简介翻译经盒子服务器。自更新使用 [`helper/updater`](../helper/updater/) 的发布源、校验与应用流程。联机有专用控制链路与转发层，AI 模型调用通过 [`agent/llm`](../agent/llm/) 发送到配置的端点。
- **分享深链**：`App.ConsumePendingDeepLink` 逐一交付待处理目标；窗体收到 `dsbox://` 冷启动参数或二次启动转交后，前端按目标进入论坛或资源市场再解析分享码。论坛媒体通过 Go 宿主的资产中间件访问。

## 本地数据与事务

[`core.InitDatabase`](../core/database.go) 按可执行文件位置查找 `dyson-sphere-box.db`，仅首次从根目录的嵌入模板 `app.db` 创建。连接池限制为一个连接，使用 DELETE 日志模式；迁移先处理旧模组关联结构，再对 [`model.RegisterModels`](../model/enter.go) 的注册对象执行 `AutoMigrate`。事务中的读写必须沿用传入的 `tx`，避免绕回全局连接。

| 数据组 | 代表结构 | 用途 |
| --- | --- | --- |
| [`model/system`](../model/system/) | `Config`、`TutorialProgress`、`LogEntry` | 配置组/键、按教程版本记录进度、日志索引；旧 `Log` 用于兼容 |
| [`model/modDependence/installed`](../model/modDependence/installed/) | `ModInstalledPackage`、`ModInstalledComponent`、`ModInstalledPackageComponent`、`ModInstalledFile`、`ModInstallTask` | 已提交的包、组件、引用、受管文件与独立的安装任务状态 |
| [`model/environment`](../model/environment/) | `EnvItem`、`EnvSyncedFile`、`EnvSaveIndex`、`EnvOperation`、`r2modman.ProfileSnapshot` | 资源库条目、游戏侧同步证据、真实存档索引、操作恢复和外部 Profile 快照 |
| [`model/forum`](../model/forum/) | `Draft` | 本地论坛草稿 |
| [`agent/model`](../agent/model/) | `Session`、`Message`、`Blackboard` | 热会话、消息与版本化计划，由单消费者合并写回。删除时先登记墓碑，再按屏障删除三类记录 |
| [游戏动作台账](../agent/model/game_action.go) | `GameAction` | 发送前同步保存操作身份与意图，原进档及操作号用于推送结算和查回。删除聊天不删除已发动作 |

`appData/` 是可执行文件旁的资源库；游戏的实际插件、蓝图、存档根目录由 [`helper/environment`](../helper/environment/) 等分别解析。日志由 [`core/diagnostics`](../core/diagnostics/) 写 JSONL（优先使用可执行文件旁的 `logs/`），[`helper/system/logging`](../helper/system/logging/) 建立 SQLite 查询索引。文件、数据库、任务快照和日志分别描述不同事实；排查写操作时应按关联号对照。

## 游戏桥与业务工具

[盒子工具](../agent/tools/enter.go) 由业务声明生成，游戏工具由[桥接插件](../agent/plugins/gamebridge/plugin.go) 从当前连接的反射目录投影。服务层不硬编码游戏能力名。连接断开后撤下目录并取消在途调用，已经提交的操作按原进档和操作号查回。详见[协商与降级](game-automation-design.md#握手与动态目录)。

## 异步接口

| 信号 | 消费方式 |
| --- | --- |
| `modDependence:installProgress` | 安装过程推送快照，市场与资源页通过前端 repository 合并；页面重载用 `ListInstallProgressSnapshots` 回读 |
| 社区缓存更新、通知与本地资源复核 | Go 发轻量提示，页面按当前会话作用域重新查询或标记旧视图 |
| `agent:sessionUpdated` | 携带会话 ID、代次、版本和删除标记，更新侧栏并检查末帧是否送达 |
| `agent:sessionDelta` | 追加当前会话的正文与思考片段，按消息 ID 替换终态。首屏、切换或版本断档时用 `GetSession` 补齐 |
| `gamebridge:statusUpdated` | 200 毫秒窗口合并的桥状态与可空遥测。仅同一进档和位置的摘要生效，跨星球敌情独立抢占 |
| `agent:gameActionUpdated` | 当前玩家原操作号的审批和游戏回执，禁止重放已发意图 |
| `agent:harnessChanged` | 注册表版本变更，激活的主控视图更新权限与开关 |
| `agent:companionUpdated` | 已去重的表情、提示和当前聊天的可选建议 |
| `agent:blackboardUpdated` | 规划黑板的有界快照，按聊天会话和黑板修订号合并 |
| `seed:searchProgress`、`seed:profileChanged` | 原生扫描进度和档案变化。聊天工具任务使用独立的进度回调 |
| 工厂生成进度 | 生成请求的 `taskId` 与游标用于读回进度和工作流执行事件；详见[生成流程](factory-seed-agent.md) |
