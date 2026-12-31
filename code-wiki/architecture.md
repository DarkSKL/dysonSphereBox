# 整体架构

[返回目录](README.md) · [后端与数据](backend.md) · [前端架构](frontend.md)

## 运行边界

Go 宿主为主窗和独立悬浮窗提供同一套主控服务。主窗通过 Wails 调用业务方法并接收事件，悬浮窗由独立 WebView2 线程接收裁剪后的增量。游戏桥、远端账号和模型端点各自管理可用性。未安装 Bridge 时，本地工具与普通对话仍可用。

```text
Windows 桌面程序
  主窗 Vue ↔ Wails 绑定与事件 ─────────────┐
  悬浮窗 Vue ↔ petwindow ↔ SurfaceHub ──┤
                                       ├─ AgentService → Harness → 四个内置插件
                                       ├─ GameBridgeService → Manager ↔ Bridge Mod
                                       └─ 业务服务 → Go 计算、SQLite、文件和远端请求

外部系统
  盒子服务器：账号、社区、市场、通知、翻译、联机协调
  Thunderstore：模组目录及发行包
  GitHub / Gitee：客户端发布与更新
  用户配置的模型端点：AI 对话与工具决策
  联机对端 / 授权中继：游戏流量的数据通道
```

本地量化、图鉴和种子计算使用随包数据。游戏目录缺失会影响游戏侧安装、同步和启动；服务器未登录或不可用会影响需要会话的远端功能。这些依赖由各自领域处理。

## 目录与依赖方向

| 路径 | 职责 |
| --- | --- |
| [`main.go`](../main.go)、[`app.go`](../app.go)、[`enter.go`](../enter.go) | 桌面宿主、单实例、生命周期、系统对话框及绑定聚合 |
| [`service/`](../service/) | Wails 业务入口，处理输入、权限、工作流、事务与结果 |
| [`helper/`](../helper/) | 领域实现：解析、求解、归档下载、文件归属、远端适配、日志和任务 |
| [`core/`](../core/) | 基础设施：运行上下文、配置、SQLite、HTTP、统一请求与缓存、诊断 |
| [`model/`](../model/) | 本地持久化模型及迁移注册 |
| [`apiDefinition/`](../apiDefinition/) | 远端接口描述、路径、请求与响应结构 |
| [`constant/`](../constant/)、[`utils/`](../utils/) | 公共事件名、状态和配置常量；低依赖通用工具 |
| [`frontend/`](../frontend/) | Vue 页面、状态、视图、随包资源及生成桥接文件；真正的前端入口在 `frontend/src` |
| [`cmd/`](../cmd/)、[`scripts/`](../scripts/)、[`deploy/`](../deploy/) | 盒子工具 Go 调用表生成、蓝图 Schema 导出、开发热重载、游戏数据生成、发布打包 |
| [`agent/harness/`](../agent/harness/) 和 [插件入口](../agent/plugins/enter.go) | 进程内能力注册、授权、调用与事件，按插件管理启停 |

主要依赖方向是 `service → helper / core / model`，`helper → core / model / apiDefinition / constant / utils`，`core → model / constant / utils`；`apiDefinition` 定义契约，实际会话和请求执行在调用方。跨域调用应复用现有业务边界：社区导入进入环境库，工厂产物由环境服务纳管，AI 通过 `AgentService.Deps` 使用已注册的业务实例。

## 主控与游戏桥

[顶层 agent](../agent/) 聚合引擎、[业务工具](../agent/tools/)、[适配器](../agent/toolkit/)、[常量](../agent/constant/)、[模型](../agent/model/) 和[本地与账号 API](../agent/api/)。[service/agent](../service/agent/) 负责 Wails 接口、会话、配置、动作与任务宿主。工具单向调用业务服务，四个插件通过 [plugins/enter.go](../agent/plugins/enter.go) 装配，不引入服务或业务工具包。[数据库注册入口](../model/enter.go) 继续聚合原有会话、消息、黑板和动作表。游戏桥管理器位于 [helper/gamebridge](../helper/gamebridge/)，独立于智能体启停。

- **应用级**。[插件入口](../agent/plugins/enter.go) 装配盒子工具、游戏桥、协调器与伴随插件。Harness 负责启停、授权、钩子、参数校验和纯内存调用。游戏插件与系统服务共用 [Manager](../helper/gamebridge/manager.go)，连接按 Hello 交集协商特性，游戏内反射目录变更后按目录修订号替换能力。详见 [游戏桥协议和动作边界](game-automation-design.md)。
- **会话级**。Fast 响应用户指令。显式开启长线规划的前台会话可以运行 Global 和只读 Worker。切换会话会停止旧会话的后台规划。伴随插件独立使用规则或显式配置的模型。详见[模型与会话生命周期](factory-seed-agent.md#ai-会话与工具)。
- **数据路径**。聊天、黑板和游戏读数从内存读取。消息与黑板异步写回，游戏写入意图在发包前同步提交。两套视图共享审批和回执台账，聊天会话和游戏进档各有独立身份。

## 生命周期

1. [`main()`](../main.go) 先尝试向已运行实例转发启动参数，再初始化诊断会话，创建 `App`，向早期可调用的系统服务注入数据库就绪信号，然后启动无边框窗口、资产服务和 Wails 绑定。论坛媒体走资产服务的 `MediaProxyMiddleware`。
2. [`App.startup`](../app.go) 保存 Wails runtime context，把冷启动深链放入待交付队列，并配置缓存更新事件。启动先加载盒子服务器和资源市场接口目录，再初始化数据库、配置和 HTTP 客户端，并应用窗口缩放。接入 [SurfaceHub](../service/system/petoverlay/surface.go) 和悬浮窗后关闭就绪通道。基础设施初始化失败会记录诊断并中止启动。
3. 就绪后依次启动常驻游戏桥、主控 Harness、通知与社区预热，迁移历史日志、建立日志索引，再调用 `EnvironmentManagerService.RecoverInterruptedOperations()`。恢复成功后异步核验市场导入索引与本地资源状态，向前端发出刷新提示。
4. 窗口关闭前，`App.beforeClose` 检查自更新交接；正在下载时可以阻止关闭。`App.shutdown` 先停悬浮窗、SurfaceHub 和通知，再取消主控任务、排空会话写回、关闭 Harness，随后释放游戏桥连接和端点。限时断开联机并停止请求和预热，等待原生种子扫描、工厂与模组任务收尾，最后停止日志索引并关闭数据库。
5. 常规构建通过 [`assets_embed.go`](../assets_embed.go) 嵌入 `frontend/dist`；`dev` 或 `bindings` 标签走 [`assets_dev.go`](../assets_dev.go)。单独的 [`main_bindings.go`](../main_bindings.go) 只反射已注册对象以生成绑定，不执行桌面启动流程。`app.db` 模板在 `app.go` 嵌入。

## 依赖清单

以下版本取自仓库的依赖声明；前端范围的实际解析见锁文件。

| 层 | 直接依赖与项目用途 |
| --- | --- |
| 桌面宿主 | [`go.mod`](../go.mod)：Go `1.25.0`、Wails `v2.17.0`。Windows 桌面运行环境见[运行说明](development.md) |
| 持久化 | GORM `v1.31.1`、`glebarez/sqlite` `v1.10.0`、`gorm.io/datatypes`；负责本地表、事务与 JSON 字段 |
| 联机与更新 | `gorilla/websocket`、`go-libp2p`、`go-multiaddr` 分别参与信令及数据链路；`go-selfupdate` 参与发布查询与更新 |
| 工厂和 AI | `yaml.v3` 用于工作流配置，`jsonschema/v6` 校验工具参数。主控复用业务注释生成 Go 调用表 |
| 前端与构建 | [`frontend/package.json`](../frontend/package.json)：Vue 3、Vue Router、TypeScript、Vite `^8.4.1`、Naive UI、Tailwind CSS、Sass、TanStack Vue Query |
| 编辑与可视化 | Three.js、ECharts、AntV G6/F2、Vue Flow、TipTap、Markdown-it、DOMPurify、Driver.js；具体入口见[前端架构](frontend.md) |
