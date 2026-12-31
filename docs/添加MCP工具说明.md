# 用 @MCP 注释添加盒子工具

盒子工具由业务函数声明，在构建时生成调用表。主控通过 Harness 在进程内直接调用 Go 函数。`@MCP:*` 是现有注释格式，运行时无需启动 MCP 服务。游戏内能力由 Bridge 的反射目录提供，接入方式见[游戏自动化](../code-wiki/game-automation-design.md)。

## 1. 从哪个包开始

1. 在 [generate.go](../agent/tools/generate.go) 列出的业务服务中选择原有函数。将工具标签和函数中文注释放在同一注释组。
2. 无参、只读、结果可直接交付的查询可以省略 `@MCP:handler`。其余工具在 [agent/tools](../agent/tools/) 的对应领域包中实现适配器。
3. 运行 `go generate ./agent/tools`。生成器会校验契约和绑定，成功后原子写入 [zz_tools.gen.go](../agent/tools/zz_tools.gen.go)。请勿手改该文件或 Wails 生成目录。
4. 检查生成差异，逐项核对工具名、参数、权限域、可见性、依赖和副作用。重复生成应得到相同文件。

| 领域包 | 职责 |
| --- | --- |
| [encyclopedia](../agent/tools/encyclopedia/) | 图鉴、成就、量化数据集查询 |
| [system](../agent/tools/system/) | 应用状态、系统日志、采集健康与启动游戏 |
| [environment](../agent/tools/environment/) | 蓝图和存档列表、资源详情、操作查回与共用回执投影 |
| [mod](../agent/tools/mod/) | 市场、安装、BepInEx、本地模组和无头服 |
| [multiplayer](../agent/tools/multiplayer/) | 联机状态、大厅、房间、成员与链路 |
| [community](../agent/tools/community/) | 论坛、回复、资源市场 |
| [blueprint](../agent/tools/blueprint/) | 求解、布局选项、生成任务与资源库变更 |
| [seed](../agent/tools/seed/) | 区间搜索、单星系查询、树形规则和任务控制 |

目录表示代码归属，`group` 决定按需发现，`domain` 决定业务授权。三者可不同。例如启动游戏的实现归在 `system`，仍需 `mod` 写权限。

## 2. 工具契约标签

| 标签 | 说明 |
| --- | --- |
| `@MCP:tool` | 标记该函数承载一个工具契约，必填 |
| `@MCP:name` | 工具名，小写蛇形命名，全局唯一，必填 |
| `@MCP:displayName` | 面向用户与模型的中文显示名，单行文本，必填；用于提示词、权限错误与前端列表 |
| `@MCP:description` | 中文单行描述，说明用途和边界，必填 |
| `@MCP:prompt` | 工具独立提示词，可重复填写多行，至少一条；建议拆分为“适用场景”和“使用规则”，仅对可执行工具发送完整内容 |
| `@MCP:domain` | 权限域：`read`、`community`、`mod`、`blueprint`、`multiplayer` |
| `@MCP:group` | 业务分组，必填：`mod`、`blueprint`、`multiplayer`、`community`、`seed`、`encyclopedia`、`system`；用于会话内按需加载与分组权限，不等同于权限域 |
| `@MCP:access` | `read` 或 `write` |
| `@MCP:destructive` | 仅写工具必填，`true` 或 `false` |
| `@MCP:depends` | 可选，逗号分隔硬依赖工具名；必须引用已存在且未隐藏的其他工具，依赖未授权时该工具不可执行 |
| `@MCP:hidden` | 可选，`true` 或 `false`，默认 `false`；开发侧高级隐藏标记，隐藏工具不注册、不进入提示词与前端列表，仅开发人员维护 |
| `@MCP:handler` | 稳定的逻辑名称，形如 `toolSearchMods`。无参只读直调查询可省略 |

输入参数通过下列标签声明。

| 标签 | 说明 |
| --- | --- |
| `@MCP:param <字段名> <JSON Schema>` | 声明一个输入字段，可重复 |
| `@MCP:required a,b` | 声明必填字段，必须能在 `param` 中找到 |
| `@MCP:schema <完整 JSON Schema>` | 声明整个输入 Schema，不能与 `param`/`required` 混用 |

无参数时生成的 Schema 限定为空对象。保留名 `load_tools` 由会话管理。生成器会拒绝无效 JSON、非法权限域、未知标签、重复名称、重复 Handler、缺失或隐藏的依赖、依赖自身等错误。业务标签不得放进注册表、领域适配器或主控服务。

## 3. 绑定与调用

### 无参只读直调

业务方法必须导出，无参数，返回 `(结果, error)`。也可使用仅接收一个已注入服务指针的导出业务函数。生成器从 [Dependencies](../agent/tools/enter.go) 解析服务类型，生成 `toolkit.AdaptEmpty` 和空依赖保护。可参考 [资源库概览](../service/environment/) 与[安装进度摘要](../service/modDependence/)。

### 有参数、写入或异步任务

保留业务函数注释里的 `@MCP:handler toolSearchMods`。在 [mod/market.go](../agent/tools/mod/market.go) 中，`func (s Tools) ToolSearchMods() toolkit.Handler` 创建强类型入口。生成器根据领域目录将调用绑定至 `s.mod.ToolSearchMods()`。每个导出的 `ToolX` 工厂只允许一个契约引用，跨域重名、签名错误、缺失或悬空方法都会使生成失败。

下面的无参入口展示如何只向模型返回健康摘要。涉及参数时，改用 `toolkit.Adapt`，第二个参数传入 `func(*Input) error`，第三个参数接收上下文和归一化后的值。

```go
// ToolGetSystemLogHealth 职责：查询日志采集状态。使用：系统诊断。边界：省略绝对路径。
func (s Tools) ToolGetSystemLogHealth() toolkit.Handler {
    return toolkit.AdaptEmpty(s.logOptions(), func(context.Context) (systemHelper.LogHealth, error) {
        return s.Logs.GetLogHealth(), nil
    }, func(v systemHelper.LogHealth) any {
        return logHealthSummary(v)
    })
}
```

[通用适配器](../agent/toolkit/typed.go) 先检查上下文，要求严格的单个 JSON 对象，拒绝未知字段。普通 `Guard` 在解码后执行。需先拒绝未授权调用的写操作用 `BeforeDecode` 调用实时权限守卫。必须先返回参数错误时，可将服务非空检查放在 `Ready`。执行前再次检查取消状态。只有成功结果才进入可选的 `project`，任务句柄沿用原始类型。

优先使用 [参数原语](../agent/toolkit/validate.go) 与[结果裁剪](../agent/toolkit/projection.go)。只在字段完全一致且不含宿主身份时复用公开请求类型。论坛等接口需要显式的受限输入，禁止模型传入登录令牌、用户密钥或其他聊天会话号。

### 状态、权限与发现

- [服务宿主](../service/agent/box_plugin.go) 注入真实业务实例、实时权限检查及蓝图和种子任务回调。工具子包不可导入主控服务。异步任务归属取自可信调用上下文，查询和取消按原会话核验。
- [微内核](../agent/harness/) 校验身份、可见性、插件和工具组开关、单工具状态、依赖、权限和参数 Schema。读写分类由业务声明确定。写入工具在调用业务服务前再次复核相应的权限域。
- 核心百科组常驻，其他组通过 `load_tools` 按需展开。禁用的插件、分组和工具不提供可调用定义。高级隐藏项不向前端或模型透露名称，调用时返回 `TOOL_UNAVAILABLE`。权限不足返回 `PERMISSION_DENIED`，校验失败返回 `INVALID_ARGUMENTS`。
- [分组元数据](../agent/tools/metadata.go) 维护显示名、提示词和顺序。高级隐藏配置沿用可执行文件旁的 `agent-visibility.json` 或 `DSBOX_AGENT_VISIBILITY_FILE` 选定的配置。模型不得通过旧会话绕开撤权。

| 权限域 | 访问规则 |
| --- | --- |
| `read` | 普通只读，仍受插件、分组和单项开关限制 |
| `community` | 社区查询和回复受 `AllowCommunity` 控制 |
| `mod` | 模组、框架、开服与游戏启动写入受 `AllowModWrite` 控制 |
| `blueprint` | 求解、生成、保存与整理受 `AllowBlueprintWrite` 控制 |
| `multiplayer` | 联机连接、房间、成员与链路写入受 `AllowMultiplayerWrite` 控制 |

游戏桥四档权限独立于以上开关。新增权限域时一起更新 [常量](../agent/constant/config.go)、[标签校验](../cmd/mcpgen/tags.go)、[代码渲染](../cmd/mcpgen/render.go)、[内核策略](../agent/harness/policy.go)、[配置读写](../service/agent/configuration.go)、宿主守卫、设置 DTO 与[前端设置](../frontend/src/components/dysonSphere/control/chat-settings.vue)。默认拒绝未配置的写权限。

## 4. 生成与验收

[生成器](../cmd/mcpgen/) 按当前构建条件读取业务包与适配器包，忽略测试和生成文件。扩充业务扫描目录时修改 [生成指令](../agent/tools/generate.go) 的 `-contract-dirs`。新增领域包时，在 [enter.go](../agent/tools/enter.go) 注册与目录同名的领域字段并最小化依赖。

```powershell
go generate ./agent/tools
go mod tidy -diff
go vet ./...
go build ./...
```

改动公开服务或 DTO 时，运行 `wails generate module`，在 `frontend` 执行 `npm run build`。仅修改工具入口时，确认 Wails 绑定和前端类型保持稳定。
