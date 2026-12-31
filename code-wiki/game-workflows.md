# 游戏资源、模组与联机

[返回目录](README.md) · [后端与数据](backend.md)

## 游戏路径与 BepInEx

`Game/StartupFilePath` 实际存储包含 `DSPGAME.exe` 的游戏目录。[`EnvironmentService.LoadOrInitDysonSphereExe`](../service/system/environment.go) 用于加载或探测；`App.SelectDysonSphereDirectory()` 处理原生选择器，取消返回空字符串，选中无效目录可以返回原路径但不会写入配置。手工设置走 `ConfigurationService.SetConfig` 的同类路径校验。

[`BepInExService`](../service/modDependence/bepInEx.go) 检查和准备框架，页面使用带预期游戏目录的 `InstallForGame` / [`UninstallForGame`](../service/modDependence/bepinex_uninstall.go)，取得写入许可后再复核游戏根。框架有独立的写入和恢复记录；完整卸载框架会处理经确认的框架目录，因而可能移除其中的插件和配置，和单包卸载的受管文件范围不同。

## Thunderstore 安装

```text
mod.vue / useModPageState
  → MarketplaceService.GetRemotePackageList / ResolveThunderstorePackage
  → InstallerService.InstallRemotePackage / UpdateRemotePackage
      → task：写入许可、任务记录、取消与进度
      → resolve：选择包及依赖组件
      → stage：下载、校验、解包并暂存
      → registry + modownership：计算引用及归属，记录恢复证据，备份并发布
      → 数据库事务提交稳定安装登记
  ← Wails 进度事件 + ListInstallProgressSnapshots
```

| 类型或函数 | 具体作用 |
| --- | --- |
| [`MarketplaceService.GetRemotePackageList`](../service/modDependence/marketplace.go) | 获取分页的来源化市场 DTO，目录、索引与视图实现位于 [`helper/modDependence/marketplace`](../helper/modDependence/marketplace/) |
| [`InstallerService.InstallRemotePackage` / `ContinueRemotePackageInstall` / `CancelRemotePackageInstall`](../service/modDependence/installer.go) | 启动安装、按冲突决定续办、取消可取消任务；续办需重新确认目标和原请求 |
| [`InstallerService.executeInstall`](../service/modDependence/installer_execute.go) | 串联完整批次预检、组件准备、框架检查、发布与提交；优先复用满足版本要求的组件，整合包按声明精确解析 |
| [`resolve.ResolveWithCatalog`](../helper/modDependence/engine/resolve/) 与 [`registry.PlanInstall`](../helper/modDependence/engine/registry/) | 分别处理依赖版本选择和安装登记差异；能满足版本与能复用文件是独立判断 |
| [`task.Run`](../helper/modDependence/engine/task/) 与 [`modownership.Plan`](../helper/modDependence/modownership/plan.go) | 任务状态、进度和提交前的取消封口；文件归属、覆盖条件、备份和回滚 |
| [`InstallerService.UninstallRemotePackage`](../service/modDependence/installer_uninstall.go) | 计算剩余组件引用，再移除独占且符合登记的文件；保留共享依赖、配置或已经被外部修改的文件 |
| [`InstallerService.CheckInstalledPackageUpdates` / `UpdateRemotePackage`](../service/modDependence/updates.go) | 检查安装项的新版本、基于当前安装和目标版本执行更新 |

包键含来源。任务记录表示本次尝试，稳定安装表表示上次成功提交，文件日志表示恢复时可执行的操作范围。失败或冲突应先读取任务与证据；页面回读进度不会自动重放写入。

## 本机资源和社区导入

[`EnvironmentManagerService`](../service/environment/manager.go) 负责扫描、查询、首次同步、导入导出和启用/禁用。`GetOverview` 提供资源概况；`PreviewInitialSync` 展示可纳管项并读取目录确认状态，`RunInitialSync` 在执行前再核验。目录解析把来源、可信度、存在性和 `NeedConfirm` 分开。

| 资源 | 实际作用范围 |
| --- | --- |
| 模组 | `ImportMod` 将目录、ZIP 或 DLL 入便携库，`EnableMod`、`DisableMod`、`DeleteMod` 按来源和同步记录变更。社区市场 `ImportMod` 通过 [市场导入](../service/market/import_mod.go) 和 [环境服务](../service/environment/mod_market_import.go) 纳管；首次导入不自动启用，更新已启用项可保持启用 |
| 蓝图 | `ImportBlueprintFiles` / `QuickImportBlueprint` / `SaveGeneratedBlueprint` 入库，`EnableBlueprint` 同步到真实蓝图目录；移动、重命名可能涉及已经同步的文件 |
| 存档 | `ListSaves` / `RefreshSaves` 索引游戏真实目录。导入和导出以实际存档文件为基础；删除工作流对文件及相关附加数据建立恢复边界 |
| 机甲与球壳 | [`managed_assets.go`](../service/environment/managed_assets.go) 对机甲和戴森球壳提供导入、列表、详情预览与删除 |
| r2modman | [`R2ModmanService`](../service/environment/r2modman.go) 维护外部 Profile 快照；按 Profile 的路径和证据单独管理 |

同一模组可能有 Thunderstore、手动、社区与外部 Profile 来源。判断文件能否替换时，使用来源身份、目录与本次操作证据；作者或包名相似不足以授权写入。工厂蓝图和论坛附件也从相应服务进入环境边界，而不是另建一套归属规则。

### 中断恢复

[`EnvironmentManagerService.RecoverInterruptedOperations`](../service/environment/operation.go) 是启动和页面重进时的公共入口；[`recovery.Coordinator.Run`](../service/modDependence/recovery/coordinator.go) 按框架 → 旧安装 → 来源文件 → 社区库 → 任务 → 历史布局 → 环境恢复的顺序协调。模组许可忙时仍可尝试恢复非模组资源；前置证据异常会保留可能重叠的文件和备份。文件已经提交但历史写入失败时，应重读现状并收尾，不能把错误一律视作未写入。详细状态见[模组引擎维护指南](../helper/modDependence/engine/README.md)。

## 无头开服与社区联机

| 工作流 | 入口与分工 |
| --- | --- |
| 本地 Nebula 无头进程 | [`HeadlessService`](../service/modDependence/headless.go) 的 `GetEnvironmentStatus`、`PrepareEnvironment`、`SaveSettings`、`StartEnvironment`、`StopEnvironment` 分别检查前置、准备文件、保存端口和档案、管理可识别的无头进程；[`helper/modDependence/headless`](../helper/modDependence/headless/) 负责进程参数、依赖、日志控制台和网络采样。准备环境会检查并报告缺失 Nebula 依赖 |
| 社区大厅与房间 | [`MultiplayerService`](../service/multiplayer/service.go) 暴露连接、列表、创建/加入/离开、邀请和链路重试；[`controller`](../service/multiplayer/controller.go) 维护会话、重连、房间快照及事件；[`apiDefinition/multiplayer`](../apiDefinition/multiplayer/) 定义房间与信令契约 |
| 游戏流量 | [`helper/multiplayer/socket`](../helper/multiplayer/socket/) 承接控制链路；[`p2p`](../helper/multiplayer/p2p/) 与 [`link`](../helper/multiplayer/link/) 处理对端直连及授权中继；[`forward`](../helper/multiplayer/forward/) 提供本地端口转发。控制会话与实际数据路径需分别排查 |

无头开服管理游戏进程；联机管理房间和可达路径。房间已加入不等于游戏端口已可连接，也不代表游戏版本、模组或档案匹配。
