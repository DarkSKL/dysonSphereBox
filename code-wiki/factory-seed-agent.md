# 工厂、种子与 AI

[返回目录](README.md) · [前端架构](frontend.md)

## 工厂工作台

[`blueprint-generator.vue`](../frontend/src/pages/dysonSphere/blueprint-generator.vue) 使用 [`factory.ts`](../frontend/src/pages/services/dysonSphere/factory.ts) 等桥接代码调用 [`factory.Service`](../service/factory/service.go)。

| 入口 | 输入、输出与边界 |
| --- | --- |
| `ListDatasets` / `DescribeDataset` | 获取内置数据集及配方元数据；资源来自 [`helper/quant/data`](../helper/quant/data/) |
| `Solve` | 将目标产量、配方与设备选项交给 [`helper/quant`](../helper/quant/) 求解；返回结果并保存可供生成时重新核对的方案快照 |
| `Generate` / `GenerateObserved` | 页面和 AI 分别走普通生成及带观察回调的生成，共用校验和执行实现。仅支持原版数据集，复核 `PlanID` 和方案内容，接替旧生成 |
| `Inspect`、`Decode`、`Encode` | 对已有蓝图做原版理论产出反算或编码/解码，编码器见 [`helper/blueprint`](../helper/blueprint/)；球壳预览另走 [`PreviewSphereBlueprint`](../service/factory/sphere_blueprint.go) |
| `ReadBlueprintChunk`、`ExportBlueprint` | 大蓝图以产物引用分片读取；导出经原生保存对话框。存到资源库则调用环境服务 |
| `EncodeWorkspaceCode` / `DecodeWorkspaceCode`、`ExportWorkspace` | 工作区参数交换与导出，区别于游戏识别的蓝图编码 |

生成器由 [`helper/blueprint/build`](../helper/blueprint/build/) 组织；生产方案位于 [`generator/schemes`](../helper/blueprint/build/generator/schemes/)，`workflow` 处理配置与执行，规划与建造子包处理候选、纬圈、区域、物流和布置。生成器做编码自检；碰撞、接驳和实际运力仍需在游戏内验收。

**生成的两条观测路径**：[`ReadGenerationProgress`](../service/factory/progress.go) 读取阶段和实体预览进度；[`DescribeWorkflow` / `GetWorkflowTask` / `ReadWorkflowEvents`](../service/factory/workflow.go) 则读取当前配置图、任务实际绑定的冻结图与真实执行事件。每次生成使用新的 `taskId`，工作流分页用外层游标 `next`。旁路有界，缺失轨迹不等于生成失败；任务结果和轨迹完整性应分别读取。见[跟踪接口](../helper/factory/workflowjournal/README.md)与[生成器开发指南](../helper/blueprint/build/generator/README.md)。

## 种子查找

普通页面使用 [`useSeedFinder`](../frontend/src/composables/dysonSphere/useSeedFinder.ts) 和 [`seedRepository`](../frontend/src/services/seed-repository.ts)，经 [`DSP-Seed-Finder/index.ts`](../frontend/src/packages/DSP-Seed-Finder/index.ts) 的 `createSeedEngine` 和规则编译接口调用专用 Worker。Worker 加载随包 WASM，负责单种子生成、恒星筛选和分批范围搜索；UI 管理选择、展示、暂停和取消。当前规则、参数及上游示例兼容性见[地图种子扫描规则](seed-scan-rules.md)，预构建产物信息见[包清单](../frontend/src/packages/DSP-Seed-Finder/manifest.json)。

```text
种子页面 → seedRepository → createSeedEngine → Worker/WASM
AI 工具 → Go SeedService.Execute → seed:mcpRequest → seed-mcp-bridge
                             ↑                        ↓
                    Wails 进度与终态方法 ←──── 本地种子引擎
```

[`SeedService.Execute`](../service/system/seed_bridge.go) 发出带请求 ID 的计算请求并管理等待、取消和收尾；[`installSeedMcpBridge`](../frontend/src/services/seed-mcp-bridge.ts) 在应用入口注册。前端按该 ID 调用 `ReportSeedBridgeProgress`、`CompleteSeedBridgeRequest` 或 `FailSeedBridgeRequest`。AI 使用前端计算桥，因此不必打开种子页，但依赖正在运行的 WebView。

## AI 会话与工具

1. [`chat.vue`](../frontend/src/pages/agent/chat.vue) 创建或读取会话；[`AgentService.SendMessage`](../service/agent/session.go) 持久化输入并发起后台对话循环。状态更新通过 `agent:sessionUpdated` 提示前端按 ID 回读。
2. [`helper/agent/llm.Client`](../helper/agent/llm/client.go) 对接用户配置的模型端点。对话状态保存在本地；模型的对话与工具调用上下文通过配置的模型端点处理。
3. [`helper/agent/mcp.NewHost`](../helper/agent/mcp/host.go) 在应用进程内用内存传输连接 MCP 客户端与服务端。工具列表先按权限域过滤，调用时仍需参数验证和业务校验。只读 `read` 域常驻；社区域中的只读工具也受社区域开关约束。
4. [`service.RegisterServices`](../service/enter.go) 注入同一组业务实例，使 AI 调用复用工厂快照、模组任务、环境权限与事务。自定义工具处理器位于 `service/agent/tools_*.go`，通过注入的类型或业务包函数执行。
5. 蓝图生成与种子任务可异步返回任务句柄；[`tasks_mcp.go`](../service/agent/tasks_mcp.go) 处理任务所有权、查询、取消与终态通知。会话持久化和后台任务运行态是独立边界，应用退出会调用 `AgentService.Shutdown`。

### 扩展 MCP 工具

直接在业务声明上维护 `@MCP:*` 注解，包括名称、描述、权限域、读写类型和输入 Schema。无参只读查询满足生成器约束时可以直接生成调用；有参数、聚合或异步任务使用未导出的 `AgentService` 处理器，并继续验证输入与权限。`go generate ./service/agent` 通过 [`cmd/mcpgen`](../cmd/mcpgen/) 生成 [`zz_mcp_tools.gen.go`](../service/agent/zz_mcp_tools.gen.go)。维护源注解和处理器，并运行 `go test ./service/agent ./cmd/mcpgen`。
