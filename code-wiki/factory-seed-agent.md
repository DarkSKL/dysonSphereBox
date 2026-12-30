# 工厂、种子与 AI

[返回目录](README.md) · [前端架构](frontend.md)

## 工厂工作台

[`blueprint-generator.vue`](../frontend/src/pages/dysonSphere/blueprint-generator.vue) 使用 [`factory.ts`](../frontend/src/services/dysonSphere/factory.ts) 等桥接代码调用 [`factory.Service`](../service/factory/service.go)。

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

地图种子页和聊天工具共用 [Go 服务实例](../service/seed/enter.go)，各自持有独立的任务与取消信号。星系生成与规则筛选由 [原生引擎](../helper/seed/engine/) 完成。

| 入口 | 调用与生命周期 |
| --- | --- |
| [地图种子页](../frontend/src/pages/dysonSphere/seed.vue) | [页面控制器](../frontend/src/composables/dysonSphere/useSeedScanner.ts) 经 [Wails 包装](../frontend/src/services/dysonSphere/seed.ts) 调用 [StartSearch](../service/seed/search.go)。桌面只保留一个扫描任务，暂停时保存连续完成的位置，重启后根据兼容的档案续扫 |
| [主控任务](../service/agent/seed_execution.go) | 通过 [ExecuteMCP](../service/seed/mcp.go) 直接调用本地 Go 实现。进度与终态由回调交给发起会话，不占桌面扫描槽，也不依赖打开种子页 |

当前请求约束见[种子工具契约](../service/seed/mcp_contracts.go)与[扫描计划校验](../helper/seed/exchange/)。[种子规则说明](seed-scan-rules.md)说明页面和工具使用的条件与边界。

## AI 会话与工具

1. [聊天页](../frontend/src/composables/agent/useChat.ts) 标记前台会话。[发送消息](../service/agent/session.go) 先更新内存，再投递不可变写回任务并启动 Fast。正文和思考片段通过 `agent:sessionDelta` 分发，`agent:sessionUpdated` 供侧栏和末帧校准使用。
2. [`agent/llm.Client`](../agent/llm/client.go) 对接用户配置的模型端点。对话状态保存在本地；模型的对话与工具调用上下文通过配置的模型端点处理。
3. [插件入口](../agent/plugins/enter.go) 统一构造盒子工具、游戏桥、会话协调与伴随插件，交给 [Harness](../agent/harness/runtime.go) 管理。盒子工具直接调用生成表中的函数，游戏工具从当前 [游戏桥反射目录](game-automation-design.md) 挂载，按内置功能域或第三方自定义域分组。卸载会撤下模型定义和钩子，并取消该插件尚在执行的调用。
4. [服务网关](../service/agent/permission.go) 注入可信身份和会话。[内核策略](../agent/harness/policy.go) 隔离盒子权限域和游戏档位，核对可见性、开关、依赖和输入 Schema。拒绝统一返回 `PERMISSION_DENIED`、`TOOL_UNAVAILABLE` 或 `INVALID_ARGUMENTS`。高级隐藏工具不提供任何名称及分组提示。
5. [系统提示词](../service/agent/prompt_builder.go) 缓存内置组摘要。百科工具常驻，其余工具由 `load_tools` 按需展开。有效进档的世界切片由游戏插件在每轮从内存读取，包含位置、敌情、可用读数和当前权限。未协商遥测时明确标记读数不可用，离线或关闭插件时省略整个切片。
6. [`service.RegisterServices`](../service/enter.go) 注入同一组业务实例，使 AI 调用复用工厂快照、模组任务、环境权限与事务。[工具注册表](../agent/tools/enter.go) 按领域分配业务服务实例。主控用[宿主回调](../service/agent/box_plugin.go) 提供计划、任务身份与通知。
7. 蓝图和种子任务返回[内存句柄](../agent/tasks/tasks.go)。[任务路由](../service/agent/task_notices.go) 按原会话和请求组交付一次终态，撤权后取消尚未完成的任务并阻止自动续轮。

### 热会话、写回和恢复

[会话快照](../service/agent/session_api.go) 来自内存。启动后首次读取按消息修订号和旧库主键恢复历史。重新打开时分配更高的 `generation`。同一代次内，正文、思考、工具调用和运行状态都推进 `revision`。[流式观察器](../service/agent/session_stream.go) 立即发送首片，连续文本按 50 毫秒窗口合并。完成、取消、工具调用和错误按原消息 ID 立即替换预览。

[前端归并](../frontend/src/composables/agent/session-delta.ts) 只接受当前会话和代次，要求 `fromRevision` 与本地版本相等。跳过重复帧及旧快照，丢序时共用一个在途快照请求。页面切离时取消动画帧、注销监听并调用 `SetActiveSession("")`。

[写回队列](../agent/store/writer.go) 对每个会话保留一个待合并批次，单消费者在事务内写入。每批最多保留 200 条消息，按稳定消息标识去重。会话摘要与黑板分别按版本更新。写失败保留脏数据，退避重试，错误通过主控状态提供。正常退出先取消并等待生产者，再给写回队列独立的四秒排空时间。进程强制终止或磁盘持续故障可能丢失尚未提交的聊天变更。游戏动作的 `submitting` 意图始终在执行前同步提交。

删除时先封闭会话并登记墓碑，等待 Fast、Global 和 Worker 退出，撤销当前聊天的待审批单，再由单消费者在同一事务中删除消息、黑板和会话。游戏动作记录独立保留。

### 会话级长线规划

[协调插件](../agent/plugins/coordinator/plugin.go) 默认可用。只有已开启长线规划的前台会话才能发现 `planning` 组。调用 `SetSessionPlanning` 不会产生模型费用。可通过 `TriggerSessionPlan` 或 Fast 的 `plan_objective` 提交目标，使用 `GetSessionBlackboard` 查看进度，`CancelSessionPlanning` 停止后台工作。

- [独立模型槽](../service/agent/planning_model.go) 由 `SetPlanningModel(provider, model)` 绑定到已配置的服务，两个空值表示跟随对话模型。指定槽失效时返回错误。Global 每次最多请求一轮，预算 60 秒，只提交阶段和产物引用。
- [黑板](../agent/plugins/coordinator/blackboard.go) 校验阶段依赖及 `(baseRevision, planEpoch)`，旧结果无法覆盖新事实。切离、取消、游戏世界变化或敌情抢占时会暂停计划。恢复历史不会自行启动推理。
- `dispatch_read_worker` 每次派发一个已获授权的查询。每会话最多三个并发槽，每项预算 30 秒。内核和调度器都拒绝写操作、破坏性操作和仅限前台的任务控制。证据只保留最近 12 项摘要。

### 伴随规则与模型额度

[伴随插件](../agent/plugins/companion/plugin.go) 只读取状态。由高到低依次显示敌情、审批、即时科技与换星反馈、机甲或电网供电提醒、前台工作状态和空闲表情。未配置伴随槽时完全依靠规则。

`SetCompanionModel` 只能选择已配置的独立服务或本地模型，清空回到规则模式。正常回复结束后才允许异步提交本轮问答摘要，最多调用一轮、八秒，禁止工具调用和账号模型回退。输出经过表情白名单、长度和数量限制。最多三条建议只用于填入草稿，不自动执行。切换会话、开始新一轮、撤销槽位或卸载插件会使旧预测失效。

### 通过 @MCP 注释扩展盒子工具

通过业务函数上的 `@MCP:*` 注释声明名称、显示名、描述、提示词、分组、权限、依赖和 Schema。运行 `go generate ./agent/tools` 后，[生成器](../cmd/mcpgen/) 在 [zz_tools.gen.go](../agent/tools/zz_tools.gen.go) 写入一一对应的 Go 调用表。无参只读查询支持直调，领域包的 `ToolX()` 工厂绑定既有 `toolX` 逻辑名。通用校验和摘要由 [toolkit](../agent/toolkit/) 提供。详见[添加盒子工具](../docs/添加MCP工具说明.md)。
