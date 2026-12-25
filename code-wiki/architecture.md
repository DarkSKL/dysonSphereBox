# 整体架构

[返回目录](README.md) · [后端与数据](backend.md) · [前端架构](frontend.md)

## 运行边界

桌面程序包含 Vue WebView 和 Go 宿主。前端通过 Wails 绑定调用 Go 方法；异步状态通常由 Go 事件提示，再由页面读取快照或更新查询缓存。本地高开销种子计算在专用 Web Worker 中运行。盒子服务器是远端依赖，仓库中对应的是其客户端契约和适配实现。

```text
Windows 桌面程序
  Vue 路由页 / 组件
    ├─ composable / repository → Wails 绑定 → Go service → helper / core
    │                                       │              ├─ SQLite / 本地资源 / 游戏目录
    │                                       │              ├─ 游戏 / Nebula 进程
    │                                       │              └─ 远端请求或联机链路
    │    前端快照和查询缓存 ← Wails 事件 ←───┘
    └─ 种子引擎封装 → Web Worker → 随包 WASM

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
| [`cmd/`](../cmd/)、[`scripts/`](../scripts/)、[`deploy/`](../deploy/) | MCP 工具生成、蓝图 Schema 导出、开发热重载、游戏数据生成、发布打包 |
| [`third_party/go-sdk/`](../third_party/go-sdk/) | 项目通过 `go.mod` 的 `replace` 使用的 MCP Go SDK 本地源码 |

主要依赖方向是 `service → helper / core / model`，`helper → core / model / apiDefinition / constant / utils`，`core → model / constant / utils`；`apiDefinition` 定义契约，实际会话和请求执行在调用方。跨域调用应复用现有业务边界：社区导入进入环境库，工厂产物由环境服务纳管，AI 通过 `AgentService.Deps` 使用已注册的业务实例。

## 生命周期

1. [`main()`](../main.go) 先尝试向已运行实例转发启动参数，再初始化诊断会话，创建 `App`，向早期可调用的系统服务注入数据库就绪信号，然后启动无边框窗口、资产服务和 Wails 绑定。论坛媒体走资产服务的 `MediaProxyMiddleware`。
2. [`App.startup`](../app.go) 保存 Wails runtime context，把冷启动深链放入待交付队列，并配置缓存更新事件。启动先加载盒子服务器和资源市场接口目录，再初始化数据库、配置和 HTTP 客户端，并应用窗口缩放；随后关闭就绪通道。基础设施初始化失败会记录诊断并中止启动。
3. 数据库初始化成功后启动通知与社区预热，迁移历史日志、建立日志索引，再调用 `EnvironmentManagerService.RecoverInterruptedOperations()`。恢复成功后异步核验市场导入索引与本地资源状态，向前端发出刷新提示。
4. 窗口关闭前，`App.beforeClose` 检查自更新交接；正在下载时可以阻止关闭。`App.shutdown` 停止通知，取消 AI 和种子桥请求，限时断开联机，停止请求和预热，等待工厂与模组任务收尾，最后停止日志索引并关闭数据库。
5. 常规构建通过 [`assets_embed.go`](../assets_embed.go) 嵌入 `frontend/dist`；`dev` 或 `bindings` 标签走 [`assets_dev.go`](../assets_dev.go)。单独的 [`main_bindings.go`](../main_bindings.go) 只反射已注册对象以生成绑定，不执行桌面启动流程。`app.db` 模板在 `app.go` 嵌入。

## 依赖清单

以下版本取自仓库的依赖声明；前端范围的实际解析见锁文件。

| 层 | 直接依赖与项目用途 |
| --- | --- |
| 桌面宿主 | [`go.mod`](../go.mod)：Go `1.25.0`、Wails `v2.17.0`。Windows 桌面运行环境见[运行说明](development.md) |
| 持久化 | GORM `v1.31.1`、`glebarez/sqlite` `v1.10.0`、`gorm.io/datatypes`；负责本地表、事务与 JSON 字段 |
| 联机与更新 | `gorilla/websocket`、`go-libp2p`、`go-multiaddr` 分别参与信令及数据链路；`go-selfupdate` 参与发布查询与更新 |
| 工厂和 AI | `yaml.v3`、`jsonschema/v6` 用于生产工作流配置；MCP Go SDK `v1.9.1` 声明由仓库内 `third_party/go-sdk` 替代 |
| 前端与构建 | [`frontend/package.json`](../frontend/package.json)：Vue 3、Vue Router、TypeScript、Vite `^8.4.1`、Naive UI、Tailwind CSS、Sass、TanStack Vue Query |
| 编辑与可视化 | Three.js、ECharts、AntV G6/F2、Vue Flow、TipTap、Markdown-it、DOMPurify、Driver.js；具体入口见[前端架构](frontend.md) |
