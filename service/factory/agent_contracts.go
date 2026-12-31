package factory

// 文件职责：承载异步蓝图生成任务查询与取消的工具契约注释。
// 使用：cmd/mcpgen 扫描本文件的 @MCP 注释生成工具注册表。
// 边界：不实现任务存储或生成逻辑，任务状态仍由 Agent 手写 Handler 管理。

// agentBlueprintGenerationStatusContract 职责：承载 get_blueprint_generation 的工具契约。
// 使用：cmd/mcpgen 读取其 @MCP 注释并绑定到手写 Handler。
// 边界：仅声明工具元数据，不查询生成任务。
// @MCP:tool
// @MCP:name get_blueprint_generation
// @MCP:group blueprint
// @MCP:description 兼容与人工复查：查询异步蓝图生成任务当前摘要（不含完整蓝图文本）；任务进行中无需轮询，终态会自动通知
// @MCP:displayName 查询蓝图生成任务
// @MCP:prompt 适用场景：当用户需要「查询蓝图生成任务」相关能力时使用。
// @MCP:prompt 使用规则：仅用于人工复查或任务通知降级，不要主动轮询进行中的任务；等待自动通知后根据真实摘要继续原任务。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolGetBlueprintGeneration
// @MCP:param taskId {"maxLength":80,"minLength":1,"type":"string"}
// @MCP:required taskId
func (service *Service) agentBlueprintGenerationStatusContract() {}

// agentBlueprintGenerationCancelContract 职责：承载 cancel_blueprint_generation 的工具契约。
// 使用：cmd/mcpgen 读取其 @MCP 注释并绑定到手写 Handler。
// 边界：仅声明工具元数据，不取消生成任务。
// @MCP:tool
// @MCP:name cancel_blueprint_generation
// @MCP:group blueprint
// @MCP:description 取消异步蓝图生成任务并丢弃结果
// @MCP:displayName 取消蓝图生成
// @MCP:prompt 适用场景：当用户需要「取消蓝图生成」相关能力时使用。
// @MCP:prompt 使用规则：取消前确认目标任务标识；取消后结果被丢弃，须按真实返回说明任务状态。
// @MCP:domain blueprint
// @MCP:access write
// @MCP:destructive false
// @MCP:handler toolCancelBlueprintGeneration
// @MCP:param taskId {"maxLength":80,"minLength":1,"type":"string"}
// @MCP:required taskId
func (service *Service) agentBlueprintGenerationCancelContract() {}
