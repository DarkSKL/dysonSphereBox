# 运行、构建与排查

[返回目录](README.md)

## 开发环境

- Windows 和 WebView2 Runtime。项目的游戏探测、进程管理、桌面窗口与发布流程以 Windows 为主。
- Go 工具链需满足 [`go.mod`](../go.mod)（声明 `1.25.0`）；Wails CLI v2 建议与模块依赖 `v2.17.0` 对齐。
- Node.js 与 npm；前端使用 Vite 8，建议使用 Node.js `22.12+`，Node.js 20 需至少 `20.19`。安装命令跟随 [`wails.json`](../wails.json) 使用 npm。
- 游戏相关操作需要有效的游戏目录。社区、账号和联机需能访问正确的盒子服务器；AI 需要配置模型端点和凭据。

在仓库根目录检查：

```powershell
go version
node --version
npm --version
wails doctor
```

## 启动桌面开发实例

从仓库根目录执行：

```powershell
.\scripts\dev.bat
```

[`scripts/dev-launch.mjs`](../scripts/dev-launch.mjs) 检查前端依赖，启动 Vite，根据 Go 绑定接口指纹按需生成绑定，构建并热重启 `build/bin/DysonSphereBox-dev.exe`。脚本按工作树设置独立 WebView 数据路径和单实例标识；需要强制刷新绑定时可用 `.\scripts\dev.bat --bindings`。它会管理自身的 Vite watcher；引用已运行的开发服务器时，使用脚本的 `-devserver` 选项。

也可以在仓库根目录运行 `wails dev`，由 [`wails.json`](../wails.json) 指定的 [`frontend/tools/dev-watcher.mjs`](../frontend/tools/dev-watcher.mjs) 启动前端监听。在 `frontend` 单独运行 `npm run dev` 适合排查静态资源与样式；独立打开 Vite 页面时，桌面方法、原生对话框和真实 Wails 事件链需要桌面宿主。

## 修改后的检查

| 改动或目标 | 命令与工作目录 |
| --- | --- |
| 前端依赖安装 | `frontend`：`npm install` |
| Go 绑定的服务、方法或 DTO 变更 | 根目录：`wails generate module`；随后检查 `frontend/wailsjs` 的差异，并运行前端构建和 Go 检查 |
| 前端生产构建与类型检查 | `frontend`：`npm run build`；开发期也可 `npm run typecheck` |
| Go 编译与静态检查 | 在根目录运行 `go mod tidy -diff`、`go vet ./...` 和 `go build ./...`。干净检出时先构建前端以提供嵌入目录 |
| AI 工具契约 | 在根目录连续执行两次 `go generate ./agent/tools`，核对生成结果稳定、工具声明和适配器一一对应 |
| 游戏桥与双视图 | 参照[现场核验](game-automation-design.md#现场核验)检查特性协商、动态目录、位置切换和审批状态 |
| 聊天增量 | 切换会话、取消运行和重新聚焦外窗，核对末帧、序号与快照回补 |
| 查看生产蓝图工作流的配置 Schema | 根目录：`go run ./cmd/blueprint-workflow-schema`；默认输出到标准输出，`-out` 可指定已有目录内的文件 |
| 静态预览生产前端 | `frontend`：`npm run preview`；桌面功能仍在 Wails 宿主验证 |

[`build-runner.mjs`](../frontend/tools/build-runner.mjs) 依次同步星纪快照、构建主窗和独立悬浮页，再用本次构建生成的声明运行 TypeScript 检查。星纪同步在上游不可用时可沿用已有快照。编译和静态检查不覆盖桌面交互。文件拖放、窗口表现、游戏写入与联机需要按场景验证。

## 本地打包和发布

从仓库根目录运行 `wails build` 构建本机桌面应用，输出位于 `build/bin/`。用于发布时，可运行：

```powershell
.\deploy\build.bat v1.2.3 balanced
```

示例版本应替换为本次版本。[`deploy/build.bat`](../deploy/build.bat) 会先生成盒子工具的 Go 调用表，再构建 `windows/amd64` 和 `windows/arm64`，可选 `quality`、`balanced`、`compact` 模型压缩档位，并通过 `-X DysonSphereBox/core.Version=…` 注入应用版本。[`package-release.ps1`](../deploy/package-release.ps1) 将产物归档到 `deploy/release/<版本>/<档位>/`，两个架构的更新 ZIP 和 `checksums.txt` 用于对应版本的 GitHub/Gitee Release。当前版本默认值与注入点在 [`core/version.go`](../core/version.go)；安装包属性另见 [`wails.json`](../wails.json) 与 [`build/windows`](../build/windows/)。

## 配置从哪里生效

| 配置 | 来源与作用 |
| --- | --- |
| `Game/StartupFilePath`、`Game/ServerArchive`、`System/AppTheme`、`System/ServerAddress` | [`core/configure.go`](../core/configure.go) 定义的本地配置组/键，保存在运行 SQLite 中，由系统和业务服务读取 |
| `DSBOX_BLUEPRINT_WORKFLOWS` | 可选进程环境变量，指向完整外部工作流目录；相对路径以可执行文件目录为基准。不设置时使用嵌入 YAML。只影响新任务，配置错误会返回失败 |
| `MODEL_COMPRESSION_MODE` | 前端模型资产的构建档位，发布脚本会设置；实际规则见[模型压缩工具说明](../frontend/tools/model-compression/README.md) |
| `DSBOX_WEBVIEW_DATA_DIR`、`DSBOX_DEV_INSTANCE_SUFFIX` | 开发宿主读取的 WebView 数据位置与单实例区分值，由开发启动脚本设置 |

## 常见问题定位

| 现象 | 优先检查 |
| --- | --- |
| 找不到嵌入资产或生成类型 | `frontend/dist` 是否已构建；是否在正确目录生成 Wails 绑定；开发期与生产期路由声明路径是否混用 |
| 改了 `app.db` 或切换工作目录，设置没有变 | 当前真正启动的 EXE 位置：SQLite 和 `appData` 位于该 EXE 同级。开发二进制与发布二进制如果处于同一目录，独立的 WebView 配置也不隔离这些便携数据 |
| 账号或社区一直没有数据 | 对照全局 `System/ServerAddress`、可达性、当前账号会话和缓存隔离键；改地址后重新建立账号会话 |
| 目录已选中但仍无法安装 | 核对是否有 `DSPGAME.exe`、配置是否已写入、当前任务许可和根身份是否变化；资源路径若显示 `NeedConfirm`，先确认写入根 |
| 模组失败或重启后状态不同 | 对照任务、稳定登记、文件恢复日志、当前磁盘证据；按[恢复章节](game-workflows.md)核对处理范围 |
| 预览正常、生成却报方案过期 | 重新量化，使用本次 `Solve` 返回的方案 ID 和快照；每次生成给新 `taskId` |
| 游戏桥无读数或工具缺失 | 依次检查进程、桥接程序、端点冲突、协商特性、目录修订号、插件开关及当前进档 |
| 想找错误所在阶段 | 查看日志页或 EXE 同级 `logs/`，按操作关联号、会话、来源和命名空间定位；日志页也可导出脱敏诊断包 |
