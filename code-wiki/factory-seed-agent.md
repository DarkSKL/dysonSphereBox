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
3. [`helper/agent/mcp.NewHost`](../helper/agent/mcp/host.go) 在应用进程内用内存传输连接 MCP 客户端与服务端。非隐藏工具始终注册；普通权限关闭仍可被 AI 感知，但不发送可执行定义且由统一网关拒绝。高级隐藏工具不注册、不进入工具目录、系统提示词和前端列表，直接调用返回通用 `TOOL_UNAVAILABLE`。
4. [`service/agent/permission.go`](../service/agent/permission.go) 实现统一权限网关，依次校验身份、会话、存在性、隐藏、组权限、工具权限、依赖、参数 Schema 与安全限制；错误统一为 `PERMISSION_DENIED`/`TOOL_UNAVAILABLE` 并带 `action: STOP`。调度层在权限不足时阻止重试和依赖工具执行，保留同批次独立已授权任务，且权限恢复后不自动恢复已中止的敏感操作。
5. [`service/agent/prompt_builder.go`](../service/agent/prompt_builder.go) 按九段顺序动态生成约 1400 字的精简系统提示词：只输出工具组权限状态、可用工具组的简短能力说明与系统规范，不包含独立的受限工具说明段，不逐项罗列工具名称、描述、提示词或长 Schema；完整参数定义由本轮模型工具清单承载，隐藏工具完全不参与；提示词按用户/会话/权限版本缓存，权限保存后立即生效。工具组公共提示词位于 [`tool_groups.go`](../service/agent/tool_groups.go) 且不引用具体工具名。
6. [`service.RegisterServices`](../service/enter.go) 注入同一组业务实例，使 AI 调用复用工厂快照、模组任务、环境权限与事务。自定义工具处理器位于 `service/agent/tools_*.go`，通过注入的类型或业务包函数执行。
7. 蓝图生成与种子任务可异步返回任务句柄；[`tasks_mcp.go`](../service/agent/tasks_mcp.go) 处理任务所有权、查询、取消与终态通知。会话持久化和后台任务运行态是独立边界，应用退出会调用 `AgentService.Shutdown`。

### 扩展 MCP 工具

直接在业务声明上维护 `@MCP:*` 注解，包括名称、显示名（`displayName`）、描述、独立提示词（可重复 `prompt`）、业务分组（`group`）、权限域、读写类型、可选依赖（`depends`）、开发侧隐藏（`hidden`）和输入 Schema。无参只读查询满足生成器约束时可以直接生成调用；有参数、聚合或异步任务使用未导出的 `AgentService` 处理器，并继续验证输入与权限。`go generate ./service/agent` 通过 [`cmd/mcpgen`](../cmd/mcpgen/) 生成 [`zz_mcp_tools.gen.go`](../service/agent/zz_mcp_tools.gen.go)；新增或删除工具时提示词随注册表自动增删。开发侧高级隐藏也可通过可执行文件同目录的 `agent-visibility.json`（或 `DSBOX_AGENT_VISIBILITY_FILE`）配置 `hiddenGroups`/`hiddenTools`，不提供前端界面。维护源注解和处理器，并运行 `go test ./service/agent ./cmd/mcpgen`。
