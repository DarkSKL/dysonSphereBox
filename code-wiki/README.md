# 戴森球盒子 · Code Wiki

戴森球盒子（`DysonSphereBox`）是《戴森球计划》的 Windows 桌面客户端。它通过 Go 后端访问本地数据库、游戏目录、进程和远端服务，通过 Vue 界面提供模组管理、资源同步、开服与联机、产线量化、蓝图、图鉴、种子查找、社区和 AI 助手。

本文档以当前检出的源码和构建配置为依据。仓库根目录同时是 Go 模块根和桌面应用根；盒子服务器、Thunderstore、第三方模型服务和游戏本体是外部依赖。

## 阅读地图

| 文档 | 内容 |
| --- | --- |
| [整体架构](architecture.md) | 进程边界、目录职责、依赖方向、启动与退出顺序 |
| [后端与数据](backend.md) | 全部业务服务组、Wails 注册、关键结构体与函数、请求、持久化和事件 |
| [前端架构](frontend.md) | 应用入口、路由和页面状态、查询缓存、可视化与本地算法包 |
| [游戏资源、模组与联机](game-workflows.md) | 安装与回滚、资源归属、本地开服和社区联机的核心调用链 |
| [工厂、种子与 AI](factory-seed-agent.md) | 量化、蓝图工作流、原生种子扫描、插件注册、会话和模型分工 |
| [游戏自动化](game-automation-design.md) | 游戏桥特性协商、动态能力、双视图、四档游戏权限与现场核验 |
| [运行、构建与排查](development.md) | 环境要求、开发命令、静态检查、绑定生成、发布和问题定位 |

## 从功能找代码

| 如果要定位 | 先看 |
| --- | --- |
| 某个页面从哪里取得数据 | [路由页](../frontend/src/pages/) → 页面导入的 composable / service → [生成的 Go 绑定](../frontend/wailsjs/go/) → 对应 Go 方法 |
| 某个 Go 服务为何没有暴露 | [根绑定组装](../enter.go) → [业务服务注册](../service/enter.go) → 领域的 `enter.go` → 重新生成绑定 |
| 某个表在什么时候创建 | [数据库初始化](../core/database.go) → [模型注册](../model/enter.go) → 领域模型 |
| 云端数据为什么仍是旧值 | 社区页面 repository → [前端查询缓存](../frontend/src/services/query.ts) → [后端请求缓存](../core/requestcache/) → 原账号和服务器作用域 |
| 文件是否已经写入、能否重试 | 对照任务快照、已提交登记、文件变更日志和真实文件；见[模组引擎维护指南](../helper/modDependence/engine/README.md) |
| 图鉴或蓝图数据从哪里来 | [图鉴数据生成](../scripts/encyclopedia/README.md)、[量化数据](../helper/quant/data/)、[生产蓝图方案](../helper/blueprint/build/generator/schemes/) |

产品功能、限制和发布记录见 [README](../README.md) 与 [CHANGELOG](../CHANGELOG.md)。扩展代码时同时参考 [AGENTS.md](../AGENTS.md) 和 [项目规范](../.codex/skills/dyson-sphere-box-project/SKILL.md)；旧说明与实现不一致时，以相关入口、注册表、清单与执行脚本为准。
