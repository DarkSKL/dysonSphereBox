# 戴森球盒子开发指南

[返回项目首页](../README.md) · [前端开发](../frontend/README.md) · [模型压缩与画质对比](../frontend/tools/model-compression/README.md)

客户端使用 Go 和 Wails v2 托管 Vue 3 前端。下面的工具链供开发和打包使用。只想运行盒子，请从项目首页下载发行包。

## 第一次启动

准备好下方的开发环境后，在 **Windows PowerShell** 中运行。已有工作副本可从最后一行开始。后文命令均在含 `go.mod` 和 `wails.json` 的仓库根目录执行。

```powershell
git clone https://gitee.com/Dark-Skl/dyson-sphere-box.git
Set-Location .\dyson-sphere-box
.\scripts\dev.bat
```

[开发脚本](../scripts/dev.bat) 会检查前端依赖，缺失或 [package.json](../frontend/package.json) 变化时在 `frontend/` 执行 `npm install`，然后并行启动 Vite、准备悬浮页、按需生成绑定并编译桌面端。首次运行需要能下载 Go 和 npm 依赖。

看到终端输出 `Using DevServer URL` 和 `Using Frontend DevServer URL`，并且桌面窗口加载完成，即可开始调试。用原终端的 `Ctrl+C` 结束这次开发会话。

### 开发环境

| 工具 | 何时需要 | 如何确认 |
| --- | --- | --- |
| Windows 10/11、Git | 克隆仓库和运行桌面端 | `git --version` |
| Go | 编译客户端、生成绑定 | `go version`，最低版本看 [go.mod](../go.mod) 的 `go` 行 |
| Node.js 和 npm | 启动脚本、前端构建 | `node --version`、`npm --version`。[Vite](https://v8.vite.dev/guide/) 支持 20.x（从 20.19 开始）或 22.12 及以上，建议使用仍受支持的 LTS 版本 |
| [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/) | 显示桌面窗口 | 用 `wails doctor` 检查，缺失时安装对应架构的运行时 |
| [Wails CLI v2](https://v2.wails.io/docs/gettingstarted/installation/) | 环境诊断、原生开发命令、手动生成绑定和发布 | 与本分支的 Wails Go 模块保持一致 |

项目使用 npm 和 [package-lock.json](../frontend/package-lock.json)。下面的命令按本分支锁定的版本安装 Wails CLI 并检查开发环境。

```powershell
$wailsVersion = go list -m -f '{{.Version}}' github.com/wailsapp/wails/v2
go install "github.com/wailsapp/wails/v2/cmd/wails@$wailsVersion"
wails doctor
```

如果终端找不到 `wails`，检查 `go env GOBIN`。输出为空时，检查 `go env GOPATH` 对应的 `bin` 目录是否在 `PATH` 中。更新后重新打开终端。

### 哪些服务和数据是可选的

- 编译和调试主窗无需部署应用服务器、安装数据库服务或登录账号。客户端使用内嵌 SQLite。
- 账号、社区、公告和联机大厅等功能需要应用服务。联调时通过客户端设置切换 `System/ServerAddress`，留空使用[默认地址](../constant/system/server.go)。切换到不同服务会清除原会话。
- 模组市场从 Thunderstore 获取包数据。安装、启停、同步和开服需要相应的游戏环境。测试写入前请准备独立副本，尤其要确认蓝图和存档的实际目标目录。

## 日常开发

| 要做的事 | 在仓库根目录运行 |
| --- | --- |
| 桌面开发，自动更新绑定并重启 Go 宿主 | `.\scripts\dev.bat` |
| 启动时强制刷新绑定 | `.\scripts\dev.bat --bindings` |
| 暂停 Go 文件变化触发的自动重编译 | `.\scripts\dev.bat -nogorebuild` |
| 调试 Go 时关闭优化和内联 | `.\scripts\dev.bat -debug` |
| 指定 Wails 开发服务地址 | `.\scripts\dev.bat -devserver localhost:34116` |
| 同时在浏览器打开开发服务地址 | `.\scripts\dev.bat -browser` |
| 使用 [Wails 原生开发流程](https://v2.wails.io/docs/reference/cli/) | `wails dev` |
| 单独安装前端依赖 | `npm --prefix .\frontend install` |
| 只看主窗页面，缺少桌面 Go 调用和运行时事件 | `npm --prefix .\frontend run dev` |

单独启动 Vite 时，先安装依赖并执行 `wails generate module`。同一工作副本一次只选一个启动入口。[启动器](../scripts/dev-launch.mjs) 会避让已占用的默认端口，实际地址看终端。原生 `wails dev` 通过 [wails.json](../wails.json) 指定的 [Vite 监听脚本](../frontend/tools/dev-watcher.mjs) 准备前端。

### 修改后何时生效

| 改动 | 使用开发脚本时的行为 |
| --- | --- |
| 主窗 Vue、TypeScript、样式或文件路由 | 通常由 Vite 热更新。新增页面后检查导航、布局和缓存 |
| 悬浮页及其共享组件 | 执行 `npm --prefix .\frontend run build:pet`，在设置中停用、重新启用并放出宠物，重新加载 `frontend/dist/pet-overlay.html`。临时隐藏会保留旧页面 |
| 已接入主程序的 Go 函数体 | 自动编译并替换桌面端。编译失败时保留当前窗口，修复保存后重试 |
| 绑定对象、导出方法、参数或返回类型 | 检测到声明变化时重新生成绑定，按差异同步并重启桌面端 |
| 新增或移除 Go 依赖 | 手动执行 `go mod tidy`，检查 `go.mod` 和 `go.sum` 的差异 |

[变更检测](../scripts/go-binding-surface.mjs) 从主包沿本地导入关系分析。未接入的包、独立命令和 `_test.go` 变化通常不会触发桌面重启。开发宿主和绑定生成分别使用 `dev` 与 `bindings` 标签，请勿同时传入。

## 从哪里改起

| 需要修改 | 入口与边界 |
| --- | --- |
| 桌面与生命周期 | [main.go](../main.go) 配置窗口、资源和拖放。[app.go](../app.go) 负责启动、退出及窗口级能力，保留初始化和清理顺序 |
| 服务与领域实现 | [service](../service/) 负责公开方法、校验、事务和审计决策。[helper](../helper/) 放查询、转换、文件操作和可复用实现 |
| 基础设施与存储 | [core](../core/) 管理运行时、数据库、配置和请求客户端。[model](../model/) 只放持久化结构与注册 |
| 接口和公共代码 | [apiDefinition](../apiDefinition/) 放相对路径与请求、响应契约。[constant](../constant/) 放状态、事件和配置键。[utils](../utils/) 保持低依赖，不反向引用业务层 |
| 页面与导航 | 在 [pages](../frontend/src/pages/) 新增文件路由，用 `definePage` 声明 `layout`、`title`、`keepAlive`。工作区入口见[导航注册表](../frontend/src/navigation/registry.ts) |
| 视图与数据 | [components](../frontend/src/components/) 放可复用组件，[composables](../frontend/src/composables/) 管生命周期与交互，[services](../frontend/src/services/) 封装 Wails 和[共享业务查询](../frontend/docs/前端共享数据仓库.md) |

页面通过 Wails 调用 Go 服务。访问应用服务器时复用 [Go 请求层](../core/request/) 和已注册的接口定义，动态路径使用 `utils.ResolveAPIPath`。认证令牌由 Go 管理，前端不直接请求应用服务器。

[应用外壳](../frontend/src/App.vue) 使用 `RouterView` 插槽中的路由决定缓存和组件键。工作区按 `route.path` 保留实例，其他页面沿用 `route.fullPath`。保活页面重新激活时检查数据是否需要刷新。

### 新增服务、模型或绑定

1. **服务**　在 `service/<领域>/enter.go` 注册服务对象，供前端调用的方法须导出。新增领域还要接入 [service/enter.go](../service/enter.go)。[根绑定清单](../enter.go) 供桌面入口和[绑定生成入口](../main_bindings.go) 共用，注册阶段不能依赖数据库已经初始化。
2. **数据库模型**　在 `model/<领域>/enter.go` 注册持久化结构。新领域还要接入 [model/enter.go](../model/enter.go)。[数据库初始化](../core/database.go) 会把注册结果交给 `AutoMigrate`。字段改名或历史数据转换应单独设计迁移并验证旧库升级。
3. **前端绑定**　新增或删除绑定方法、修改签名或调整前端可见的 DTO 后刷新绑定。开发脚本未运行时执行 `wails generate module`。只修改内部实现或未暴露的存储结构，通常无需手动生成。

更新后用新类型构建前端，再编译 Go。不要手改 `frontend/wailsjs/`、`frontend/src/components.d.ts` 或 `frontend/src/typed-router.d.ts`。

## 验证改动

全新检出后，可以按以下顺序验证，无需启动桌面。某一步失败时先解决该步骤报告的问题。

```powershell
npm --prefix .\frontend install
wails generate module
npm --prefix .\frontend run build
go build ./...
go test ./...
go vet ./...
```

[前端构建](../frontend/tools/build-runner.mjs) 会为 Windows 的 amd64、arm64 准备主题设计器的轻量入口，随后同步星纪快照、构建主窗和设计器、写入独立悬浮页，再用本轮生成的声明执行类型检查。远端和本地 Git 引用都不可用时，可沿用已有星纪快照。没有可用快照时需先解决同步失败。

[常规 Go 构建](../assets_embed.go) 会嵌入 `frontend/dist`。如遇 `pattern all:frontend/dist: no matching files found`，先完成前端构建。[开发和绑定构建](../assets_dev.go) 使用轻量占位资源。

| 局部检查 | 命令或检查点 |
| --- | --- |
| 快速检查 Vue 与 TypeScript | `npm --prefix .\frontend run typecheck` 使用开发态声明。发布构建使用 [tsconfig.build.json](../frontend/tsconfig.build.json) 和 `.cache/build/` 下的新声明 |
| 只跑显示缩放测试 | `go test ./helper/system/display` |
| 校验主题配置与设计器 | `npm --prefix .\frontend run test:themes` 编译内置控件模板，执行编辑命令，再用 Go 逐份核对生成的配置和手册样例 |
| 生成开放手册 | `npm --prefix .\frontend run guide:themes` 在控制台给出独立的输出目录，包含离线网页、控件目录、带中文补全的规范、官方模板和示例素材 |
| 浏览已构建的前端 | `npm --prefix .\frontend run preview`，桌面交互仍需在实际宿主验证 |
| 变更窗口或页面 | 验证日夜主题、高 DPI、页面切换和重新进入。悬浮窗还要验证最小化、恢复、临时隐藏与鼠标穿透的退出方式 |
| 变更文件操作 | 使用隔离样例覆盖同名冲突、中断恢复和回滚。根目录是推测值或仍需确认时，不得据此覆盖用户文件 |

### 修改个人主题

1. 文件导入与设计器共用 [格式定义](../helper/theme/spec/theme.schema.json)、[控件目录](../helper/theme/spec/catalog.json) 和 [列表部位](../helper/theme/spec/lists.json)。新增字段时同步更新 TypeScript 类型、属性编辑、示例和 [编写手册](themes/主题编写手册.md)。不要在配置中接收组件路径、CSS 选择器或可执行脚本。
2. [模板编译插件](../frontend/tools/theme-parts.mjs) 只拆分官方组件的副本。调整业务组件的条件分支、插槽、标签顺序和类名时，检查同模块的控件定位，并在应用后的真实页面上核对点击对象和原确认流程。预览与设计只用示例数据。
3. 正常发布仍然只分发主程序。第二档起登录后，盒子将匹配架构的启动器写入同一解压目录。独立进程只注册主题服务，启动和正式保存时向当前服务器复核身份。打包检查需覆盖入口生成、直接双击、普通关主窗、降档、退出、保留副本拒绝访问和离线切换。
4. 请用独立目录的测试库验证导入、换号与草稿恢复。发布手册只打包 `guide:themes` 本次输出的内容，切勿包含用户的 `appData`、数据库或日志。

## Windows 上排查 WebView2 启动失败

先区分编译失败和窗口创建失败。Vite 与 Go 都已成功，创建控制器仍报 `800700aa` 或 `8000ffff` 时，按下面的顺序排查。

1. 在原终端停止本次开发会话，确认同一工作副本没有重复启动。查看 `wails doctor` 的 WebView2 检查结果，并确认开发输出目录和系统临时目录可写。
2. 开发脚本默认给每个工作副本分配独立的 WebView2 数据目录。若自行设置过 `DSBOX_WEBVIEW_DATA_DIR`，确认没有多个实例共用。可在新的 PowerShell 窗口临时指定一个空目录再启动。

```powershell
$env:DSBOX_WEBVIEW_DATA_DIR = Join-Path $env:TEMP ("dsbox-check-" + [guid]::NewGuid())
.\scripts\dev.bat
```

若仍失败，先退出开发实例，再用 [icacls](https://learn.microsoft.com/zh-cn/windows-server/administration/windows-commands/icacls) 检查构建目录和开发程序的完整性标签。

```powershell
icacls '.\build\bin'
icacls '.\build\bin\DysonSphereBox-dev.exe'
```

只有开发输出目录明确标为低完整性（`Low Mandatory Level`），且你有权调整时，才执行下列命令，将中完整性标签限定在该目录及其继承项。

```powershell
icacls '.\build\bin' /setintegritylevel '(OI)(CI)M'
.\scripts\dev.bat
```

标签正常时跳过此操作。保留错误码、启动阶段和终端输出，避免直接删除浏览器资料、数据库或资源库。

通过开发脚本运行时，`dyson-sphere-box.db`、`logs/` 和 `appData/` 与开发程序同在 `build/bin/` 下。根目录的 `app.db` 只用作首次创建数据库的模板，详见[数据库路径逻辑](../core/database_path.go)。

## 打包 Windows 发行版

构建本机可运行的桌面程序可执行 `wails build`。制作可供自动更新的双架构发行包，请在根目录运行[发布脚本](../deploy/build.bat)。不带参数会交互询问版本和模型压缩档位。

```powershell
.\deploy\build.bat
```

非交互调用可用 `.\deploy\build.bat v1.2.3 balanced`，将示例版本替换为本次发布版本。脚本接受 `X.Y.Z` 或 `vX.Y.Z`，统一为带 `v` 的标签，并通过 `-ldflags` 注入 [core.Version](../core/version.go)。

| 模型压缩档位 | 贴图最大边长 |
| --- | --- |
| `quality` 或 `1` | 1024 px |
| `balanced` 或 `2`，默认 | 512 px |
| `compact` 或 `3` | 256 px |

开发时读取原始 GLB。发布时先构建 amd64，再让 arm64 复用相同的前端资源和绑定。[打包脚本](../deploy/package-release.ps1) 检查程序架构，生成归档、SHA-256 清单和模型报告。产物位于 `deploy/release/<版本>/<档位>/`。

- 核对两个架构的 EXE、`build-profile.json` 和 `model-compression-report.json`。每个 ZIP 内只应包含 `DysonSphereBox.exe`。
- 发布时在 Gitee 和 GitHub 的同一版本标签下上传同一档位的 `DysonSphereBox_windows_amd64.zip`、`DysonSphereBox_windows_arm64.zip` 与 `checksums.txt`。保留附件原名，避免更新器找不到对应文件。

## 提交贡献

优先复用现有服务和组件。Go 使用中文注释说明职责、使用方式和边界。影响文件、配置或运行状态的操作应记录可追溯的操作日志，避免记录凭据。界面沿用 Naive UI、Tailwind 和 SCSS 主题变量。涉及引导控件时同步检查[步骤](../frontend/src/tutorials/registry.ts)和[选择器](../frontend/src/tutorials/selectors.ts)。

- **反馈问题**　在仓库提交 Issue，附上 Windows 版本与架构、盒子版本或提交号、复现步骤、期望与实际结果。日志、截图和 GIF 请遮挡账号、令牌、用户目录及其他私人信息。
- **提交修改**　一个 Pull Request 聚焦一个问题。说明改动范围、验证命令、结果及尚未验证的场景。界面改动附实际截图或短 GIF，文件写入和迁移改动说明失败时如何恢复。
- **检查差异**　运行 `git status --short` 和 `git diff --check`，核对依赖锁文件与生成声明的变更。保留已有测试，排除本地数据库、日志、临时样例和打包产物。
