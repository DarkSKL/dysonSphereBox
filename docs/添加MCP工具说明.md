# 添加 MCP 工具说明

本文说明在 DysonSphereBox 中添加内置 AI 助手 MCP 工具的完整流程。工具契约的唯一来源是**业务包函数上的 `@MCP:*` 注释**，`service/agent` 只保留复杂工具的手写 Handler、运行期桥接和生成注册表。

## 1. 总体规则

1. 在业务包函数注释中声明工具契约，不要写在 `service/agent` 中。
2. 工具名使用 `snake_case`，描述使用中文单行文本，并说明边界或副作用；同时声明中文显示名与工具独立提示词。
3. 简单只读无参数查询可以不写手写 Handler，由生成器生成直调闭包。
4. 写工具、带参数工具，以及需要聚合、裁剪、脱敏、异步任务或等待状态的工具必须保留手写 Handler。
5. 工具可见性、执行权限与提示词相互独立：普通权限开关只控制执行权限，高级隐藏仅由开发/服务端配置控制，提示词由 `PromptBuilder` 按当前状态动态生成。
6. 修改注释或代码后运行：

```powershell
go generate ./service/agent
go test ./cmd/mcpgen ./service/agent
go build ./...
```

不要手改以下文件：

- `service/agent/zz_mcp_tools.gen.go`
- `frontend/wailsjs/**`

## 2. 工具契约标签

写在业务函数注释中，常见格式：

```go
// @MCP:tool
// @MCP:name query_something
// @MCP:description 查询某类业务数据，最多返回指定条数且不返回原始文件内容
// @MCP:domain read
// @MCP:group system
// @MCP:access read
func QuerySomething(...) ...
```

基础标签：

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
| `@MCP:handler` | Agent 层手写 Handler 方法名；简单只读直调查询可省略 |

输入参数标签：

| 标签 | 说明 |
| --- | --- |
| `@MCP:param <字段名> <JSON Schema>` | 声明一个输入字段，可重复 |
| `@MCP:required a,b` | 声明必填字段，必须能在 `param` 中找到 |
| `@MCP:schema <完整 JSON Schema>` | 声明整个输入 Schema，不能与 `param`/`required` 混用 |

约束：

- 没有参数的工具自动生成：
  ```json
  {"additionalProperties":false,"properties":{},"type":"object"}
  ```
- Schema 只用于向模型说明参数，网关会在执行前按 Schema 校验参数，但不能替代 Handler 内的业务规则校验。
- 不支持的标签、非法 JSON、重复工具名、重复 Handler 绑定、缺少 `@MCP:displayName`/`@MCP:prompt`、缺少 `@MCP:group` 或 group 不在允许列表中、依赖自引用/未知工具/隐藏工具都会使生成失败。
- `load_tools` 是会话保留工具名，不能用作 `@MCP:name`。
- `service/agent` 的任意注释中禁止出现 `@MCP:*`，否则生成失败。

### 2.1 工具分组与按需加载

`@MCP:group` 把工具归入业务分组，供 AI 助手在会话中按组加载工具；它与权限域 `@MCP:domain` 相互独立：

- 百科分组 `encyclopedia` 常驻可见；其他分组通过保留工具 `load_tools` 加载，只加载当前存在可执行工具的非隐藏分组。
- 会话根据最近的成功加载或工具调用记录恢复常用分组（历史记录最多保留两个已激活分组，当前轮请求内的调用不受该上限限制）。
- 未结束的蓝图生成或种子异步任务会自动保留对应分组（`blueprint`、`seed`），直到任务结束。
- 关闭执行权限后，分组与工具仍会出现在系统提示词的权限状态与受限工具摘要中，但不会发送可执行定义与参数结构，且后端统一网关拒绝调用。
- 高级隐藏工具或工具组对所有发现入口完全不可见：不注册到 Host、不进入工具目录、系统提示词、`ListTools` 或前端列表，直接构造调用返回 `TOOL_UNAVAILABLE`。
- `group` 影响按需加载、分组权限与提示词分组状态；单个工具权限由 `domain` 开关控制。例如 Mod 只读查询写作 `domain read` + `group mod`，Mod 写操作写作 `domain mod` + `group mod`。

## 3. 分类、读写和权限开关

`domain` 代表**权限域**，不代表页面或业务模块名词。

| domain | access | 对应配置 | 设置页显示 | 行为 |
| --- | --- | --- | --- | --- |
| `read` | `read` | 无开关 | 只读 | 始终可执行，不能被写入开关关闭 |
| `community` | `read`/`write` | `Agent/AllowCommunity` | 社区工具 | 默认关闭；关闭时社区读写工具仍可感知，但不可执行，且社区业务组视为未开启 |
| `mod` | `write` | `Agent/AllowModWrite` | Mod 写入 | 默认关闭；关闭时仍可感知，但不可执行 |
| `blueprint` | `write` | `Agent/AllowBlueprintWrite` | 蓝图写入 | 默认关闭；关闭时仍可感知，但不可执行 |
| `multiplayer` | `write` | `Agent/AllowMultiplayerWrite` | 联机写入 | 默认关闭；关闭时仍可感知，但不可执行 |

注意：

- 只读工具即使属于 Mod、蓝图或联机能力，也必须使用 `@MCP:domain read`、`@MCP:access read`；社区只读工具使用 `@MCP:domain community`、`@MCP:access read`，由社区开关统一控制。
- `@MCP:group` 决定工具所属业务分组；按需加载分组不能绕过 `domain` 权限过滤。
- 写工具必须使用非 `read` 域，并显式写 `@MCP:destructive true` 或 `false`；社区写工具可使用 `@MCP:domain community`。
- 统一权限网关是唯一执行的授权判定；Handler 内的 `allowDomain` 二次校验保留为纵深防御。

### 3.1 工具组权限与高级隐藏

- 工具组执行权限覆盖单个工具：组关闭时组内全部工具不可执行；组开启后再判断工具 `domain` 开关。组重新开启后恢复各工具原有独立配置。
- 现有 `Agent/AllowCommunity` 同时作为社区业务组执行权限；其他业务组默认开启，可由开发/服务端配置覆盖：`Agent/AllowGroupMod`、`Agent/AllowGroupBlueprint`、`Agent/AllowGroupMultiplayer`、`Agent/AllowGroupSeed`、`Agent/AllowGroupEncyclopedia`、`Agent/AllowGroupSystem`（值为 `true`/`false`，异常值默认拒绝）。这些覆盖项不提供前端界面，也不通过通用配置接口修改。
- 高级隐藏支持代码级 `@MCP:hidden true` 与开发/服务端配置文件。默认读取可执行文件同目录的 `agent-visibility.json`，也可用环境变量 `DSBOX_AGENT_VISIBILITY_FILE` 指定路径：

  ```json
  {
    "hiddenGroups": ["seed"],
    "hiddenTools": ["open_game"]
  }
  ```

  文件不存在视为未配置；JSON 非法时失败关闭（列表报错、网关拒绝执行）。隐藏配置变化后，活动会话下一轮提示词与工具目录立即过滤隐藏项，历史消息中残留的隐藏工具调用与结果也会在构造模型历史时剔除。

### 3.2 统一权限网关

所有工具执行路径（模型调用、`Host.Call`、服务端工具入口、工具目录分流）都汇入 `AgentService.authorizeToolCall`，依次校验：

1. 当前用户身份（来自后端账号会话或本地桌面身份，不信任前端/模型字段）
2. 会话有效性（会话必须存在且已加载）
3. 工具是否存在
4. 工具组与工具是否被高级隐藏
5. 工具组执行权限
6. 工具自身执行权限
7. 声明依赖是否可执行
8. 参数大小与 JSON Schema
9. 业务 Handler 内的资源权限与安全限制

权限不足统一返回：

```json
{
  "success": false,
  "error": {
    "code": "PERMISSION_DENIED",
    "message": "当前未获得该工具的使用权限",
    "toolDisplayName": "安装模组",
    "groupDisplayName": "模组管理",
    "retryable": false,
    "action": "STOP"
  }
}
```

隐藏或不存在工具统一返回：

```json
{
  "success": false,
  "error": {
    "code": "TOOL_UNAVAILABLE",
    "message": "请求的工具不可用",
    "retryable": false,
    "action": "STOP"
  }
}
```

调度层收到停止型权限错误后禁止自动重试、阻止相同工具/受限分组及依赖工具继续执行，保留同批次独立已授权任务，并在模型重复尝试受限调用时写入确定性的中止回复；权限恢复后不会自动恢复已中止敏感操作，新用户消息才会解除会话中止标记。

### 3.3 动态系统提示词

`PromptBuilder` 按固定九段顺序生成精简系统提示词（约 1400 字）：身份职责、全局行为规范、保密规则、工具调用与权限规则、工具组权限状态、当前可用工具组、依赖与协作规则、数据真实性与结果约束、权限不足中止/回复/权限变更与执行原则。

- 工具组权限状态：每个可见分组一行，包含显示名与执行状态（已开启/部分受限/未开启）；隐藏分组完全不出现。
- 当前可用工具：只列出当前存在可执行工具的工具组与简短能力说明，不在系统提示词中逐项罗列工具名称、描述、提示词或长 Schema；具体可执行工具定义由本轮模型工具清单提供。
- 已删除独立的受限工具说明段：权限状态与受限工具组能力已由工具组权限和可用工具组摘要覆盖，不发送具体工具名称、参数结构、执行说明或可执行定义。
- 隐藏工具：不发送任何名称、分组、描述或提示词。
- 工具独立提示词仍随 `@MCP:prompt` 自动注册与维护，作为后续按需展开的元数据来源；工具组公共提示词定义在 `service/agent/tool_groups.go`，不得引用具体工具名；系统提示词按用户 ID + 会话 ID + 权限/可见性版本缓存，权限保存后清空缓存。

当前 `community` 社区开关以及 `mod`、`blueprint`、`multiplayer` 三个写入域开关已由设置页控制，不需要新增开关。

## 4. 添加工具示例

以下示例中的业务服务类型、方法和依赖字段用于展示写法；实际添加时应替换为现有业务服务方法，或先在 `service/agent/service.go` 的 `Dependencies` 与 `service/enter.go` 中注入对应服务。

### 4.1 简单只读直调查询：不写 Handler

适用条件：

- 只读工具，无输入参数；
- 只调用一个业务服务查询；
- 业务侧已有导出零参数查询方法或导出包级查询函数；
- 返回结果已经是工具需要的结构；
- 不需要权限校验、裁剪、脱敏、聚合、异步任务或等待状态。

推荐在业务包中提供包级查询函数和 DTO，避免给 Wails 绑定的服务结构体增加新的导出方法。示例：

```go
package factory

// DatasetList 职责：描述数据集列表工具结果。
// 使用：MCP 工具直调返回；边界：只包含摘要字段。
type DatasetList struct {
	// Items 职责：保存数据集摘要；使用：工具结果 items 字段；边界：无数据时为空切片。
	Items []quant.DatasetInfo `json:"items"`
}

// GetDatasetList 职责：加载并返回原版量化数据集列表摘要。
// 使用：MCP 工具直调入口；前端页面继续调用 Service.ListDatasets。
// 边界：状态码非 OK 时返回错误；不暴露外部 Mod 数据和全量配方。
// @MCP:tool
// @MCP:name list_datasets
// @MCP:description 列出可用量化数据集（一期仅原版）
// @MCP:domain read
// @MCP:group encyclopedia
// @MCP:access read
func GetDatasetList(service *Service) (DatasetList, error) {
	response := service.ListDatasets()
	if response.Status.Code != "" && response.Status.Code != "OK" {
		return DatasetList{}, errors.New(response.Status.Message)
	}
	items := make([]quant.DatasetInfo, 0, len(response.Data))
	items = append(items, response.Data...)
	return DatasetList{Items: items}, nil
}
```

这里没有 `@MCP:handler`。生成器会检查：

- 函数已导出；
- 首参数是指向业务服务的指针；
- 返回 `(结果, error)`；
- 该服务类型能在 `service/agent/service.go` 的 `Dependencies` 中找到注入字段。

生成代码大致为：

```go
s.readOnlySpec("list_datasets", "...", "encyclopedia", schema, func(ctx context.Context, args json.RawMessage) (any, error) {
	if err := agentToolkit.Decode(args, &struct{}{}); err != nil {
		return nil, err
	}
	if s.Deps.Factory == nil {
		return nil, errors.New("量化服务不可用")
	}
	return factory.GetDatasetList(s.Deps.Factory)
})
```

要求：

- 不带 `@MCP:handler` 的契约目前只支持**无输入参数只读直调**。
- 如果业务方法本身已满足条件，也可以直接把契约注释写在导出的零参数业务方法上。
- 直调业务函数应返回工具可直接序列化的结构，避免把需要裁剪或聚合的逻辑留在 Agent 层。

### 4.2 带参数或需要复杂处理的只读工具：保留 Handler

只要存在以下任一情况，就需要手写 Handler：

- 有输入参数；
- 需要默认值、范围校验、枚举校验；
- 需要截断、字段裁剪、脱敏或多服务聚合；
- 依赖 Agent 任务状态、会话上下文或异步状态。

业务函数注释：

```go
// SearchSomething 职责：按关键词查询业务条目。
// 使用：页面搜索与 MCP 搜索工具。
// 边界：不访问其它来源，不返回完整详情。
// @MCP:tool
// @MCP:name search_something
// @MCP:description 按关键词搜索条目，返回摘要列表
// @MCP:domain read
// @MCP:group system
// @MCP:access read
// @MCP:handler toolSearchSomething
// @MCP:param keyword {"maxLength":100,"minLength":1,"type":"string"}
// @MCP:param page {"default":1,"minimum":1,"type":"integer"}
// @MCP:required keyword
func SearchSomething(keyword string, page int) ([]SomethingSummary, error) {
	// 业务实现
}
```

在 `service/agent/tools_*.go` 中添加未导出 Handler：

```go
// toolSearchSomething 搜索业务条目。
// 使用：search_something；边界：只返回摘要并限制分页范围。
func (s *AgentService) toolSearchSomething(ctx context.Context, args json.RawMessage) (any, error) {
	var input struct {
		Keyword string `json:"keyword"`
		Page    int    `json:"page"`
	}
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	keyword := strings.TrimSpace(input.Keyword)
	if keyword == "" || len([]rune(keyword)) > 100 {
		return nil, errors.New("keyword 不能为空且不超过 100 字符")
	}
	if input.Page == 0 {
		input.Page = 1
	}
	if input.Page < 1 {
		return nil, errors.New("page 必须大于等于 1")
	}
	if s.Deps.SomeService == nil {
		return nil, errors.New("业务服务不可用")
	}
	result, err := s.Deps.SomeService.SearchSomething(keyword, input.Page)
	if err != nil {
		return nil, err
	}
	// 组装模型可消费的摘要结构
	return map[string]any{"items": result}, nil
}
```

### 4.3 写工具：必须保留 Handler 并校验开关

写工具契约示例：

```go
// InstallSomething 职责：安装指定业务资源。
// 使用：设置页或资源页；边界：支持取消，不覆盖未确认文件。
// @MCP:tool
// @MCP:name install_something
// @MCP:description 安装指定资源，失败时返回明确原因
// @MCP:domain mod
// @MCP:group mod
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolInstallSomething
// @MCP:param packageKey {"maxLength":300,"minLength":1,"type":"string"}
// @MCP:required packageKey
func InstallSomething(packageKey string) (*InstallResult, error) {
	// 业务实现
}
```

对应 Handler 必须二次校验权限：

```go
// toolInstallSomething 安装指定资源。
// 使用：install_something；边界：先校验写入权限，再调用安装服务。
func (s *AgentService) toolInstallSomething(ctx context.Context, args json.RawMessage) (any, error) {
	if !s.allowDomain(agentConstant.DomainMod) {
		return nil, errors.New("Mod 写入工具未启用")
	}
	var input packageKeyArgs
	if err := agentToolkit.Decode(args, &input); err != nil {
		return nil, err
	}
	packageKey := strings.TrimSpace(input.PackageKey)
	if packageKey == "" {
		return nil, errors.New("packageKey 不能为空")
	}
	if s.Deps.Installer == nil {
		return nil, errors.New("安装服务不可用")
	}
	result, err := s.Deps.Installer.InstallSomething(packageKey)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"packageKey": packageKey,
		"message":    result.Message,
	}, nil
}
```

写工具必须：

- 注释中有 `@MCP:handler toolXxx`、`@MCP:displayName` 与至少一条 `@MCP:prompt`；
- Handler 是 `*AgentService` 的未导出方法；
- 签名固定为：
  ```go
  func (s *AgentService) toolXxx(ctx context.Context, args json.RawMessage) (any, error)
  ```
- 统一权限网关会在进入 Handler 前校验执行权限，Handler 内建议继续保留 `s.allowDomain(agentConstant.DomainX)` 作为纵深防御；
- 返回可序列化摘要或明确中文错误，不返回密钥、完整蓝图或本应隐藏的路径。

## 5. 自动注册流程

当前 `service/agent/generate.go` 扫描以下业务包：

- `service/environment`
- `service/factory`
- `service/forum`
- `service/market`
- `service/modDependence`
- `service/multiplayer`
- `service/system`

生成器同时扫描 `service/agent` 中的手写 Handler 方法。

新增或修改工具后：

```powershell
go generate ./service/agent
```

生成器会：

1. 扫描业务函数上的 `@MCP:*` 注释；
2. 校验工具名、显示名、工具提示词、group/domain/access、Schema、依赖声明、隐藏标记、Handler 签名和唯一绑定；
3. 对无 Handler 的只读直调契约生成闭包；
4. 将显示名、独立提示词、依赖与隐藏标记写入 `toolMeta`，按工具名排序写入 `service/agent/zz_mcp_tools.gen.go`，自动完成注册、权限判断与提示词组合。

新增或删除工具后，只需维护业务函数注释并重新运行生成器；提示词随注册表生成自动增删，不需要在 `service/agent` 中重复硬编码工具说明。

生成源与基线文件的维护方式不同：

- `service/agent/zz_mcp_tools.gen.go`：**自动生成**，由 `cmd/mcpgen` 根据业务函数上的 `@MCP:*` 注释写入，禁止手改。
- `service/agent/testdata/mcp_tools_baseline.json`：**人工维护的测试基线快照**，生成器不会写入。`TestGeneratedToolsMatchBaseline` 会按工具名比对 `name`、`description`、`group`、`domain`、`readOnly`、`destructive` 与 `inputSchema`；新增或修改工具元数据（尤其新增字段）时，需要手动同步该 JSON，并同步更新 `service/agent/tools_generated_test.go` 中 `baselineTool` 结构与比较逻辑。

如果新增了新的业务包目录，需要同步更新：

- `service/agent/generate.go` 的 `-contract-dirs`
- `service/agent/tools_generated_test.go` 中 `TestGeneratedFileUpToDate` 的 `-contract-dirs` 参数

如果新增了业务服务依赖，需要在以下位置补充注入：

- `service/agent/service.go` 的 `Dependencies`
- `service/enter.go` 的 `RegisterServices` 注入

然后运行：

```powershell
go test ./cmd/mcpgen ./service/agent
go build ./...
```

## 6. 设置页面开关控制

### 6.1 使用现有开关

如果新写工具属于现有权限域，不需要修改设置页开关：

- Mod、BepInEx、开服等写操作使用 `@MCP:domain mod`；
- 量化求解、蓝图生成/保存/整理使用 `@MCP:domain blueprint`；
- 联机连接、房间、成员、链路操作用 `@MCP:domain multiplayer`；
- 论坛只读查询与回复写入使用 `@MCP:domain community`，由社区工具开关统一控制。

同时为新工具选择合法的 `@MCP:group` 业务分组；分组只决定模型在会话中通过 `load_tools` 按需加载哪些工具，不替代权限域开关。

设置页路径：

```text
frontend/src/components/dysonSphere/control/chat-settings.vue
```

“设置与工具”抽屉中已有“工具写入权限”区域，包含 Mod 写入、蓝图写入、联机写入和社区工具开关。新增工具会自动出现在“可用工具”列表中，其显示名、业务分组、`domain` 标签和权限状态由后端 `ListTools` 返回；隐藏工具不会出现在列表中。

现有权限链路：

```text
设置页 n-switch
  -> frontend/src/composables/agent/useChat.ts 的 settingsForm/saveSettings
  -> frontend/src/services/agent.ts 的 saveAgentSettings
  -> AgentService.SaveSettings
  -> constant/agent/config.go 中的 Agent 配置键
  -> permissionVersion 递增 + clearPromptCache
  -> 统一权限网关 authorizeToolCall（实时读取配置）
  -> currentToolDefs / PromptBuilder / Handler 二次校验
```

普通权限保存后不需要重建 Host 或新建会话：下一轮模型请求立即按新权限生成系统提示词与可执行工具目录，进行中的调用也由网关实时拒绝或放行。

### 6.2 添加新的写入域和开关

如果新工具必须使用新的权限域和独立开关，需要完成后端、生成器、前端和文档联动。以下以假设的新域 `save`（存档写入）为例。

#### 第一步：增加常量和配置键

修改 `constant/agent/config.go`：

```go
const (
	ConfigKeyAllowSaveWrite = "AllowSaveWrite"
)

const (
	DomainSave = "save"
)
```

默认不写配置即为关闭，`readBoolConfig` 只有值为 `"true"` 才返回开启。

#### 第二步：更新生成器允许的 domain

修改 `cmd/mcpgen/parse.go` 中 `@MCP:domain` 的校验枚举，加入 `save`。

修改 `cmd/mcpgen/render.go` 的 `domainConstant`，增加：

```go
case "save":
	return "agentConstant.DomainSave"
```

重新运行 `go generate ./service/agent`。

#### 第三步：更新 Agent 后端权限和设置 DTO

修改 `service/agent/dto.go`：

- `StatusDTO` 增加 `AllowSaveWrite`；
- `SettingsDTO` 增加 `AllowSaveWrite`；
- `SaveSettingsRequest` 增加 `AllowSaveWrite`。

修改 `service/agent/service.go`：

- `allowDomain` 增加 `DomainSave` 分支，读取 `ConfigKeyAllowSaveWrite`；
- `settingsFromConfig` 返回 `AllowSaveWrite`；
- `GetStatus` 映射 `AllowSaveWrite`；
- `SaveSettings` 记录旧值，写入新配置，并加入失败回滚列表；
- `hostSignatureForConfig` 增加 `AllowSaveWrite`，保证开关变化后重建 MCP Host。

新 Handler 中增加权限校验：

```go
if !s.allowDomain(agentConstant.DomainSave) {
	return nil, errors.New("存档写入工具未启用")
}
```

#### 第四步：更新前端设置页面

修改 `frontend/src/pages/services/agent.ts`：

- `AgentStatus`、`AgentSettings`、`AgentSaveSettingsRequest` 增加 `allowSaveWrite: boolean`。

修改 `frontend/src/composables/agent/useChat.ts`：

- `settingsForm` 初始值增加 `allowSaveWrite: false`；
- `openSettings` 从 `getAgentSettings()` 回填；
- `saveSettings` 提交 `allowSaveWrite`。

修改 `frontend/src/pages/agent/chat.vue`：

- `writePermissions` 增加“存档”状态摘要；
- 设置页“工具写入权限”区域增加开关：
  ```vue
  <div class="agent-permission-row">
    <div>
      <strong>存档写入</strong>
      <p>修改、删除或整理本地存档</p>
    </div>
    <n-switch v-model:value="settingsForm.allowSaveWrite" :disabled="settingsSaving" />
  </div>
  ```
- `domainLabel` 增加 `case 'save': return '存档'`。

如果修改了 Wails 绑定使用的 DTO 或服务方法签名，按项目规则运行：

```powershell
wails generate module
```

不要手改 `frontend/wailsjs/**`。

#### 第五步：验证

```powershell
go generate ./service/agent
go test ./cmd/mcpgen ./service/agent
go build ./...
cd frontend
npm run build
```

## 7. 添加前检查清单

- [ ] 工具契约注释写在业务包函数上，不在 `service/agent` 中。
- [ ] 工具名唯一且为 `snake_case`，不使用保留名 `load_tools`。
- [ ] 已声明中文 `@MCP:displayName`、单行 `@MCP:description` 与工具独立 `@MCP:prompt`（多行可重复填写）。
- [ ] 已声明合法的 `@MCP:group` 业务分组。
- [ ] 只读工具使用 `domain=read`、`access=read`（社区工具使用 `domain=community`）。
- [ ] 写工具使用正确的写入域，并显式声明 `destructive`。
- [ ] 如有硬依赖，已用 `@MCP:depends` 声明且目标存在、未隐藏；工具组公共提示词未引用具体工具名。
- [ ] 如需高级隐藏，已在开发侧使用 `@MCP:hidden true` 或 `agent-visibility.json` 配置，不新增前端界面或接口。
- [ ] 写工具和复杂只读工具保留 `@MCP:handler` 及手写 Handler。
- [ ] Handler 为未导出 `toolXxx`，签名符合 `(context.Context, json.RawMessage) (any, error)`。
- [ ] 写 Handler 在方法体内保留 `allowDomain` 纵深防御。
- [ ] 简单只读直调查询没有参数，且业务函数返回 `(工具可用结果, error)`。
- [ ] 新增业务包或依赖时，已更新 `generate.go`、`tools_generated_test.go`、`Dependencies` 和 `RegisterServices`。
- [ ] 已运行 `go generate ./service/agent`，不手改生成文件。
- [ ] 工具元数据变化时，已手动同步 `service/agent/testdata/mcp_tools_baseline.json` 及 `baselineTool` 字段（含 `group`）。
- [ ] 已运行 `go test ./cmd/mcpgen ./service/agent ./helper/agent/...`、`go vet ./...`、`go build ./...` 和必要的前端构建。
