# 游戏自动化与桥接协议

[返回目录](README.md) · [主控会话与模型](factory-seed-agent.md) · [主窗与悬浮窗](frontend.md#主控和独立悬浮窗)

**Bridge 目录是游戏能力的唯一来源。** Mod 用 SDK 特性反射注册查询、动作和流。游戏连接后，客户端自动把目录投影到主控的内存注册表。新增能力无需登记客户端名称或补写工具包装。发现、模型可见性、执行授权和游戏端实际执行分别校验。

```mermaid
flowchart LR
    Main[主窗] <-->|Wails| A[AgentService]
    Pet[悬浮窗] <-->|白名单命令和增量| H[SurfaceHub]
    H <--> A
    A --> R[Harness]
    R --> Box[盒子工具]
    R --> C[会话协调器]
    R --> P[伴随插件]
    R --> B[游戏桥插件]
    B <-->|目录与查询| M[Manager]
    B -->|动作申请| G[主控动作网关]
    G -->|提交意图| DB[(SQLite)]
    G -->|预演、执行、查回| M
    M <-->|回环 WebSocket| Mod[Bridge Mod]
```

## 常驻连接

桌面配置完成后启动 [DefaultManager](../helper/gamebridge/manager.go)，所有业务入口共用一条反向 WebSocket 连接。应用退出时先让 Agent 停止提交，再关闭连接并回收本进程发布且未被改写的端点。独立调用同样通过管理器获取已协商的连接。

| 状态 | 管理器行为 |
|---|---|
| `game_offline` | 每 2.5 秒用 Win32 进程快照查找普通游戏，排除 Nebula 无头服，不监听端口。 |
| `bridge_missing` | 未找到桥接主程序集。手动重连可为自定义安装路径开启监听，仍要求普通游戏正在运行。 |
| `endpoint_conflict` | 保留外部程序的活动端点及无法核实的文件，报告原因并低频复检。 |
| `bridge_waiting` | 独占发布回环随机端口，等待插件反连。接收连接后立即停止进程轮询，依次完成 Hello、分页目录和首次会话读取。 |
| `connected_menu` | 目录可用，尚无有效进档。仅允许无需会话的查询。 |
| `connected_ingame` | 在运行或暂停的进档中接收已协商的遥测。暂停、联机与未确定模式均禁止执行动作。 |

[收发器](../helper/gamebridge/wire.go) 在同一写锁内分配递增序号并发包，单一读协程按 `ack` 和 `opcode` 配对应答。超时只注销该请求，断线不重放。目录变更推送 `6` 暂停旧编号调用，重新获取完整目录后原子替换。状态推送 `7` 切档或时钟回退时递增 `ControlEpoch`、清空现场和旧订阅，后续按需订阅使用新标识。动作完成推送 `8` 按原操作身份分发，事件订阅溢出会显式关闭，重新订阅后应使用 `5` 查回未决记录。

[系统服务](../service/system/game_bridge.go) 通过 `GetStatus` 提供当前快照，`ListCapabilities` 按需返回带 Schema 的能力列表，`Reconnect` 只等待复检结束。订阅 `gamebridge:statusUpdated` 后读取首帧，后续状态按 200 毫秒窗口合并，相同内容不重复发送。进程内的敌情抢占和异步回执独立于此节流窗口。

## 握手与动态目录

[Hello](../helper/gamebridge/catalog.go) 使用 `opcode 1` 和协议版本 1，支持 `catalog_metadata_v1` 和 `runtime_telemetry_v1`。应答仅确认请求中 `features` 与客户端支持列表的交集。没有共同特性时响应数据为空对象，不按模组版本字符串推断支持情况。每条连接通过 `opcode 2` 按同一目录修订号分页取全，再通过 `opcode 3` 读取当前会话，后续变化由 `opcode 7` 通知。协商成功后 Bridge 通过独立的 [opcode 9 遥测](../helper/gamebridge/telemetry.go) 推送现场读数。目录后的首帧可能早于会话查询应答，客户端在确认会话后按线序应用。

[目录解码](../helper/gamebridge/capability.go) 保留原名、提供方、主版本、会话要求、副作用、投递方式以及输入、输出、预演和样本 Schema。`CapabilityInfo` 把 Schema 转为适合 Wails 的对象，执行前仍依据管理器保存的原契约复核。可选字段缺失不阻断发现。

| 字段 | 归一化与约束 |
| --- | --- |
| `provider`、`major`、`requiresSession` | 旧目录缺失时分别取名称首段、1、真。显式多段提供方按完整前缀核对，冲突项不投影到工具总线 |
| `domain` | `game`、`assist`、`forbidden` 限于 `world`、`mecha`、`inventory`、`research`、`factory`、`logistics`、`construction`、`mining`、`dyson`、`combat`、`space`、`blueprint`、`system`。第三方保留符合 `^[a-z][a-z0-9_]{0,31}$` 的原值。缺失或不合法时按提供方之后的第一段命名空间分组 |
| `tags`、`riskLevel` | 最多保留 8 个标签。风险可收紧权限。禁忌提供方的查询和动作均锁定为禁忌 |
| `allowDuringThreat` | 仅显式声明提供方为 `game` 或 `assist` 的动作可保留真值。第三方、旧版推断身份和查询均无敌情放行资格 |

[游戏桥插件](../agent/plugins/gamebridge/plugin.go) 将内置能力投影到 `game_<domain>`，第三方投影到 `game_mod_<domain>`。例如 `example.plugin.demo` 声明 `custom_mod_domain` 时归入 `game_mod_custom_mod_domain`。模型使用唯一工具别名，台账和契约复核使用能力原名。跨连接不得重用动态编号。缺少某个可选 Mod 时，目录自然缩减。

[插件入口](../agent/plugins/enter.go) 统一装配插件，构造函数不执行 I/O。挂载时注册钩子和能力。[注册表](../agent/harness/registry.go) 按版本发布视图。停用插件、工具组或单项能力会撤下对应的模型定义并取消受影响的调用。禁用游戏插件只停止它的业务订阅与投影，应用级连接仍由管理器持有。首轮只提供核心工具和 `load_tools`，其他组按需展开，隐藏项不参与发现。

## 遥测与按需读取

协商 `runtime_telemetry_v1` 后，Bridge 独立推送 `opcode 9`。订阅者按当前存档接收三类消息。

| 帧类型 | 处理规则 |
| --- | --- |
| `threat` | 目录后与会话变化时接收基线。桥端完成连续两次清晰读数的防抖。来源星球可以与玩家位置不同 |
| `summary` | 只接受与会话完全相同的 `planetId`，包括双方均为空的太空位置。旧星球摘要即使时钟更大也不得更新新位置及其时钟。机甲、本地与全局电网、科研和戴森球子块可为空，展示时不补零 |
| `event` | `tech_unlocked` 和 `planet_changed` 立即分发给进程内订阅者。进入太空时换星载荷中的星球字段可以为空 |

[模型现场摘要](../agent/plugins/gamebridge/plugin.go) 和[两个视图](../frontend/src/services/game-display.ts) 优先展示星球名。进入太空后用 `starName` 显示“星系 A”，恒星名也缺失时显示“太空”。仅有旧会话数据时仍可显示星球编号。摘要和普通状态按 200 毫秒窗口合并，抢占与离散事件独立分发。

[按需读流](../helper/gamebridge/read_stream.go) 仅在显式调用时为目录中的流申请一次性订阅，消费首帧或事件后退订。业务查询保留原始字段、数字精度与可选字段的缺省语义。客户端不根据名称或 Schema 填补空数组。未协商遥测的旧连接不接收第 9 号帧，也不会自动补发业务查询。

## 权限、预演与动作台账

| 设置值 | 游戏读写行为 |
|---|---|
| `readonly` | 只开放普通查询与流，默认值。 |
| `approval` | 非禁忌动作先预演，登记待审批意图，玩家确认后再复核提交。 |
| `auto` | 所有非禁忌动作免确认执行，包括拆除和第三方动作。已确认敌情下仅受信的防御动作可继续。 |
| `forbidden` | 允许禁忌能力，游戏动作均免确认。与其他档位共用物理和遥测保护。 |

能力原名使用 `forbidden.` 前缀、提供方为 `forbidden` 或风险为 `forbidden`，满足任一条件就要求禁忌档。所有档位均保留单机运行、进档和时钟、契约、控制代次、全局写入互斥及急停保护。旧配置只有 `AllowGameWrite=true` 且新档位为空时迁移为审批。盒子业务域独立控制，游戏档位不会授予安装、卸载、保存蓝图、联机或社区操作权限。

1. [动作网关](../service/agent/game_execution.go) 从可信调用上下文绑定玩家、聊天会话、工具调用与真实进档。审批档先预演，成功后保存参数、预演摘要、能力契约、位置、时钟、权限和代次，生成五分钟有效的 `proposed` 记录。`approval_required` 仅表示等待确认。
2. 两个窗口共用 [ApproveGameAction、RejectGameAction](../service/agent/game_actions.go)。玩家确认时按原操作号查库并再次进入内核校验。自动与禁忌档省去玩家确认，仍需通过同一[提交路径](../helper/gamebridge/action.go)的全局互斥、身份复核、预演及现场检查。
3. 发送前通过 [SubmitGameAction](../agent/store/game_action.go) 同步写入 `submitting` 意图。批准操作使用数据库条件更新竞争同一条待审批记录。写入失败不发包，落盘后再次校验身份、控制代次与敌情。
4. 同步应答、完成推送和 `RecoverGameAction` 的查回结果按原 `(sessionId, operationId)` 单向结算，迟到未决状态不能覆盖终态。急停取消在途上下文并撤销未提交审批。已发操作只能查回，不能换号重发，也不能假定已经撤回。

## 敌情与切档

[读协程](../helper/gamebridge/session.go) 按线序处理 Bridge 推送。敌情由 Bridge 在游戏端统一判断并完成连续清晰读数防抖。客户端只消费 `active`、`incomplete` 和原因码，不能根据能力名、标签或威胁百分比自行宣布安全。

`active` 从假变真时，桥接管理器立即更新 `ControlEpoch`。游戏插件将信号转发给内核，协调器推进活跃会话的 `PlanEpoch` 并取消旧规划和只读任务。伴随插件优先显示警报。上层审批凭据绑定原进档、位置和控制代次，过期凭据不能复用。来源是其他星球时同样抢占。

若建造任务已经发出，客户端不会假设急停能撤回该帧。只能凭原进档与操作号查回回执，再按最新事实核验。未提交的待审批项可以直接撤销。

只要协商了遥测，缺少本进档基线或 `incomplete=true` 就禁止所有写入，包括防御动作和禁忌档。基线完整且有警报时，只有符合可信元数据条件并由上层明确许可的动作可提交。未协商遥测的旧桥仍执行单机、进档、预演、代次和契约检查，但无法提供敌情保护。

换星使旧摘要和旧订阅失效，同档全局敌情继续有效。进档标识、存档引用变化或时钟回退时清空旧摘要和敌情。断线时同时清空协商结果与能力目录。下一次连接重新握手，不能继承旧授权。

## 会话与双视图

[服务组](../service/agent/enter.go) 只暴露一个主控服务。设置页通过四档选择器保存游戏权限。插件状态和单项开关由 [管理接口](../service/agent/harness_api.go) 提供，审批、拒绝、查回与急停由 [动作接口](../service/agent/game_actions.go) 提供。状态变更通过 `agent:harnessChanged` 和 `agent:gameActionUpdated` 通知界面。

[会话循环](../service/agent/session_run.go) 复用既有 LLM 运行器。异步任务在进程内交付一次终态，按来源能力复核自动续轮权限。退出时停止主控运行和插件，随后释放游戏桥及数据库。

- Fast 负责前台回复，Global 按需提交带黑板基础版本和计划代次的补丁。Worker 仅可并发调用获准的只读能力。离开会话时停止后台规划，删除会话时通过写回屏障清理消息与黑板，保留已发动作台账。详见[会话协调](factory-seed-agent.md#会话级长线规划)。
- [伴随插件](../agent/plugins/companion/plugin.go) 独立读取事件。未配置专用模型时只运行确定性规则，绝不回退到对话模型。主窗使用 Wails 事件，独立悬浮窗通过 [SurfaceHub](../service/system/petoverlay/surface.go) 接收按焦点裁剪的快照和增量。隐藏时停止投递，收起时只发表情变化，溢出时换代补快照。

## 现场核验

1. **连接与发现**。从只读档开始。未启动游戏时确认没有占用端口，启动后核对反向连接、目录修订号和进档标识。使用 `ListCapabilities` 查看真实名称、来源、分组依据和 Schema，不以固定数量或能力名称判断成功。
2. **兼容与隔离**。核对 Hello 应答只包含共同特性。未协商遥测时应显示读数不可用。第三方能力只能进入扩展分组，不能凭标签或名称获得敌情放行。关闭工具组后模型不能继续调用。
3. **遥测与换档**。在同一进档核对两个视图中的位置和读数。离开星球后不再展示旧星球电网，跨星球敌情继续生效。读档或断线使旧控制代次和审批凭据失效。
4. **审批与回执**。只在有授权的环境中核验实际动作。审批档下两个窗口共用原操作号。拒绝或急停后不得发送待审批动作。已提交但状态不明时先查回执，禁止通过重复提交验证结果。

[后续扩展设想](game-automation-proposals.md) 单独保留专业分工、物品预留和跨阶段施工的讨论。这些设想尚未实现，不参与当前注册或权限判定。
