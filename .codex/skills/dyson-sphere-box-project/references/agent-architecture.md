# Agent 与游戏桥架构规范

本文档定义 `develop/client` 中智能体子系统（`agent/`）、主控服务边界（`service/agent/`）、常驻游戏桥（`helper/gamebridge/`）以及双视图联动（`service/system/petoverlay/` + `helper/system/petwindow/`）的强制工程规范。所有新增或修改相关模块的开发者与 AI 代理必须严格遵守。

---

## 1. 顶层 `agent/` 目录职责与依赖 DAG

`agent/` 是客户端独立的一级智能体子系统根目录，统一收编智能体相关的常量、持久化模型、外部契约、微内核、插件、通用适配器、分域工具与运行时引擎，方便工程师在一个根目录内完整阅读与维护：

```text
agent/
├── constant/       # Agent 专属配置键、事件名、状态、权限域、提示词与容量常量（零项目依赖）
├── model/          # Agent 专属 GORM 表结构与 RegisterModels()（仅由 model/enter.go 聚合迁移）
├── api/            # Agent 外部接口与发布清单契约
│   ├── local/      # 本地模型引擎与模型发布资源清单
│   └── agentai/    # 账号 AI 接口路径与响应结构
├── harness/        # 纯 Go 微内核：注册表、四档+分域策略、钩子管线、内存事件总线、JSON Schema 校验
├── plugins/        # 万物皆插件目录（每插件独立子目录 + enter.go 唯一装配入口）
│   ├── enter.go    # Dependencies & Build()，唯一插件装配口
│   ├── boxtools/   # 盒子工具插件外壳
│   ├── gamebridge/ # 游戏桥反射能力投影与现场摘要插件
│   ├── coordinator/# 会话级 Fast/Global/Worker/Blackboard 长线规划协调插件
│   └── companion/  # 只读规则 + 可选独立轻量模型的球体伴随插件
├── toolkit/        # 通用强类型工具适配器内核（typed.go / validate.go / projection.go / util.go）
├── tools/          # 8 大业务域盒子工具适配层（全部接入 agent/toolkit 适配器）
│   ├── enter.go    # Registry、Dependencies、Specs()、Capabilities()
│   ├── metadata.go # ToolMeta、ToolSpec、GroupRegistry、DisplayName
│   ├── generate.go # //go:generate go run ../../cmd/mcpgen ...
│   ├── zz_tools.gen.go # cmd/mcpgen 自动生成的编译期 1:1 强绑定表（严禁手改）
│   ├── encyclopedia/ # 离线图鉴、成就、量化数据集
│   ├── system/       # 应用状态、系统诊断日志与采集健康、启动游戏
│   ├── environment/  # 资源库概览、蓝图/存档列表、环境操作查回与共用摘要
│   ├── mod/          # Thunderstore 市场/安装/冲突/卸载、BepInEx、本地模组、无头服
│   ├── multiplayer/  # 联机状态、大厅、房间读写、成员管理、异步投影等待
│   ├── community/    # 论坛读写与资源市场查询
│   ├── blueprint/    # 量化求解、布局参数解析、蓝图异步生成与蓝图库 CRUD
│   └── seed/         # 异步区间种子搜索、星系查询、树形规则解析与任务控制
├── llm/            # OpenAI 兼容协议、流式解码与模型客户端
├── runtime/        # 对话与工具调用循环执行器
├── store/          # SQLite 持久化与单消费者有界异步写回队列
├── settings/       # 多厂商连接档案解析与密钥隔离
├── tasks/          # 进程内任务上下文与去重句柄
├── audit/          # 对话、工具与日志脱敏审计
├── accountai/      # 托管账号 AI 传输与密钥管理
├── dsh/            # DeepSeek 账号登录与会话管理
└── localmodel/     # 本地模型下载、进程托管与按需借用
```

### 强制边界与依赖方向（严禁破坏 DAG）

- **`service/agent/`**：仅作为薄 Wails 绑定服务层（`AgentService` + `ServiceGroup`），负责 Wails 暴露方法、热会话调度、模型/权限配置、游戏动作网关与悬浮窗窄接口；**不得再平铺 `tools_*.go` 胶水文件**。
- **`helper/gamebridge/`**：保留在 `helper/` 作为应用级常驻游戏桥单例（被 `service/system/GameBridgeService`、`service/system/petoverlay`、`app.go` 与 `agent/plugins/gamebridge` 共同借用，不专属于 `agent/`）。
- **`agent/harness/`**：**只允许导入标准库、`DysonSphereBox/agent/constant` 与 `github.com/santhosh-tekuri/jsonschema/v6`**。严禁导入插件、业务 `service/`、`agent/tools/`、Wails 或 GORM。
- **`agent/toolkit/`**：只允许导入标准库与 `DysonSphereBox/agent/harness`，零业务依赖。
- **`agent/plugins/<name>/`**：
  - 严禁导入 `service/` 或 `agent/tools/`；
  - 插件之间**严禁横向导入或直接传递实例**，仅通过 `agent/harness` 的事件总线与宿主注入的窄回调通信；
  - 每个插件目录必须提供规范入口 `plugin.go`：`const ID`、`type Deps struct`、`func New(Deps) *Plugin`、`Manifest() harness.PluginMeta`、`Mount(ctx, *harness.Runtime) error`、`Unmount(ctx) error`；
  - 插件的钩子必须在 `Mount` 内通过 `rt.RegisterHooks` 登记，停用或卸载时由微内核在同一注册版本原子摘除能力与钩子并取消在途上下文；
  - 所有插件统一在 `agent/plugins/enter.go` 的 `Build(Dependencies)` 装配，构造阶段不执行 I/O、不连接数据库或游戏。
- **`agent/tools/<domain>/`**：可导入业务 `service/*`、`agent/toolkit`、`agent/harness`、`agent/tasks`、`agent/constant`、`core`、`apiDefinition/*`、`helper/*`，但**严禁反向导入 `service/agent`**；需要读写主控进程内状态时，通过 `agent/tools/enter.go` 的窄回调/接口注入。
- **`helper/`**：除 `helper/system/logging` 引用 `agent/constant` 常量外，生产代码严禁导入 `service/` 或 `agent/`。
- **`model/enter.go`**：统一聚合 `agent/model.ModelGroup` 进入 `AutoMigrate`，保持 SQLite 表结构兼容。

---

## 2. 强类型工具适配器与 `@MCP:*` 代码生成规范

1. **单一契约源**：所有盒子工具的元数据与输入 Schema 通过 `@MCP:*` 注释声明在 `service/*` 对应业务函数上方，**严禁在 `agent/tools/` 或 `service/agent/` 写 `@MCP:*` 注释**，也严禁维护第二份手工工具名单。
2. **全面使用 `agent/toolkit` 适配器**：
   - 有参、写入、裁剪或异步工具在 `agent/tools/<domain>/` 实现 `func (s Tools) ToolXxx() toolkit.Handler`，使用 `toolkit.Adapt[In, Out]` 或 `toolkit.AdaptEmpty[Out]`；
   - 参数归一化与校验统一复用 `agent/toolkit/validate.go`（`TrimText`、`NormalizePage`、`OneOf`、`PositiveUint`、`BoundedLimit` 等）；
   - 列表截断与字节预算裁剪统一复用 `agent/toolkit/projection.go`（`ClipSlice`、`BudgetItems`）；
   - 写入工具通过 `AdaptOptions.BeforeDecode` 调用 `toolkit.Authorized(s.Write)` 复核权限，普通服务非空校验用 `AdaptOptions.Guard` / `Ready` 注入 `toolkit.Require(...)`；
   - 业务函数上保持 `@MCP:handler toolXxx`，由 `cmd/mcpgen` 编译期 1:1 绑定到 `agent/tools/<domain>` 对应的 `ToolXxx()`，任何缺失、重名、签名不符或孤儿方法均在生成期失败。
3. **无参只读直调**：简单零输入且结果可直接交付的只读查询可省略 `@MCP:handler`，由 `cmd/mcpgen` 自动生成 `toolkit.AdaptEmpty` 直调闭包。
4. **生成命令**：变更 `@MCP:*` 注释或适配器绑定后，必须运行 `go generate ./agent/tools`，绝不手改 `agent/tools/zz_tools.gen.go`。

---

## 3. 游戏桥接入与四档游戏权限规范

1. **应用级唯一常驻桥**：全应用只允许使用 `gamebridge.DefaultManager()` 一条反向 WebSocket 长连接，遵循六态状态机（`game_offline`、`bridge_missing`、`bridge_waiting`、`endpoint_conflict`、`connected_menu`、`connected_ingame`），严禁在插件或业务服务中自建第二条桥接连接或后台轮询业务能力。
2. **协议接入与动态发现原则**：
   - 客户端生产代码（Go / TS / Vue / JS）不得硬编码具体游戏能力名或前缀猜测，也不得按能力名修补业务响应中省略的可选空数组，业务载荷保持透明透传；
   - 能力目录完全通过 `opcode 2` 实时反射获取；运行时敌情、轻量摘要与离散事件通过 Hello `features` 能力协商（`catalog_metadata_v1`、`runtime_telemetry_v1`）后由独立 `opcode 9` 协议推送接入；当对端未声明可选特性时平滑降级，不发起后台轮询或自动补查；
   - 客户端侧元字段校验：内置提供方（`game` / `assist` / `forbidden`）按内置功能域归组，第三方 Mod 按合法标识符保留自定义域并隔离到独立 `game_mod_<domain>` 分组；
   - 客户端纵深防御：仅对显式可信内置提供方（`game` / `assist`）认可 `allowDuringThreat: true`，非内置提供方在客户端侧一律强制清零为 `false`；
   - 摘要与抢占边界：`opcode 9` `summary` 必须按可空星球 ID 严格匹配当前会话位置（兼容太空 `nil == nil`），防止换星或切档时旧位置摘要污染电网与时钟；`threat` 允许跨星球全局抢占。
3. **四档游戏权限与不可绕过底线**：
   - 四档仅约束游戏桥能力，**绝不授予任何盒子写入域（`mod` / `blueprint` / `multiplayer` / `community`）权限**：
     - `readonly`（默认）：仅查询与按需流；
     - `approval`：非禁忌动作须预演 → 登记待审批 → 玩家确认 CAS 提交；
     - `auto`：所有非禁忌动作免确认自动执行（含拆除与第三方 Mod）；
     - `forbidden`：开放禁忌能力（满足 `forbidden.` 前缀、`provider == "forbidden"` 或 `riskLevel == "forbidden"` 任一条件均需禁忌档），游戏动作免确认。
   - **不可绕过安全底线（所有档位生效）**：单机运行态、全局写入互斥、发包前预演、控制代次 `ControlEpoch` 复核、协商遥测后缺基线或 `incomplete == true` 全量拦截（含防御动作与禁忌档）、`SubmitGameAction` 同步落盘成功后才发包、急停取消在途上下文并撤销未提交审批、已发动作只按原 `(sessionId, operationId)` 经 `opcode 5` 查回、绝不换号重放。

---

## 4. 内存优先热会话、多 Agent 协调与伴随旁路

1. **低开销内存权威 + 异步写回**：
   - 聊天会话与黑板在内存中为权威状态，短锁生成不可变快照后锁外分发事件与投递持久化；
   - SQLite 历史消息与黑板走 `agent/store/writer.go` 单消费者有界写回队列（稳定 `MessageID` 幂等入库、删除代次墓碑与有序屏障、退出独立 4 秒排空）；**只有 `SubmitGameAction` 保持同步落盘**；
   - 聊天流使用版本化增量 `agent:sessionDelta`（前端 rAF 合并与单次丢序回补），禁止回退为全量 `GetSession` 轮询。
2. **会话级多 Agent 协调（`agent/plugins/coordinator/`）**：
   - `Fast` 是前台对话唯一指令入口；`Global` 无可执行工具，仅提交带 `(baseRevision, planEpoch)` 的阶段补丁；`Workers`（≤3）严格只读并发受限；
   - 规划完全绑定当前活跃会话：切离会话（`SetActiveSession`）立即停止后台规划，删除会话立即销毁会话与黑板（保留已提交/待决/终态 `agent_game_actions`）。
3. **球体伴随旁路（`agent/plugins/companion/`）**：
   - **Layer 1（默认）**：纯内存确定性规则映射 0ms / 0 Token 表情，所有输出表情 ID 必须存在于 `frontend/src/pet/renderer/catalog.ts`；
   - **Layer 2（可选）**：仅在用户显式配置了独立轻量/本地模型槽位（`CompanionModel`）时异步运行，**严禁配置托管账号模型，空槽或失效时严禁静默回退到主对话模型**。

---

## 5. 双视图 `SurfaceHub` 与悬浮窗协议规范

- 主窗（Wails 事件）与独立悬浮窗（`service/system/petoverlay/surface.go` → `helper/system/petwindow/surface.go`）共享同一 `AgentService` 与 `GameBridgeManager`，绝不引入第二个助手服务或第二套审批台账。
- `petwindow.Options.Snapshot` **仅用于首次挂载**恢复布局与本地便签，严禁塞入实时业务增量。
- 实时业务消息走独立有界 `SurfaceQueue`（每批上限 32 条或 1 MiB），由原生 STA 线程单次唤醒批量投递至 `window.__dsboxPetSurface`：
  - 窗口隐藏时：**0 下行 IPC**；
  - 窗口可见但卡片收起时：仅推送去重后的表情变化；
  - 展开 `brain` / `monitor` / `notes` 卡片时：先补发该卡片快照，再按 `(epoch, seq)` 增量同步，丢序只重补快照，绝不重放控制命令。
- 悬浮窗上行消息必须通过 `petwindow.ValidSurfaceAction` 严格白名单校验，禁止透传任意工具名、参数或脚本；审批动作只回传 `operationId`，与主窗共用后端归属校验与数据库 CAS。

---

## 6. 工程规模、代码洁净度与验证规范

- **文件体量红线**：新增或重构的生产 Go 文件保持 **≤ 350 行**（核心状态机 ≤ 450 行），超过即按单一职责拆分，严禁把多领域胶水堆成千行大文件。
- **零死代码与零测试污染**：
  - 及时清理废弃文件、无引用符号、过时兼容分支与空目录，绝不在生产结构体中遗留仅供单测使用的字段或私有钩子；
  - 阶段性重构验证通过后，按工作区策略清理临时测试脚本、冗余 `*_test` 文件与无用夹具，保留干净精简的生产代码库。
- **标准验证门禁**：
  - 修改 `@MCP:*` 或 `agent/tools/` 后运行 `go generate ./agent/tools`；
  - 修改 Wails 绑定方法或 DTO 后运行 `wails generate module`；
  - 提交前必跑：`go mod tidy -diff`、`go vet ./...`、`go build ./...`，以及 `frontend` 下的 `npm run build`（含 `pet-overlay.html` 与 `vue-tsc --noEmit`）。
