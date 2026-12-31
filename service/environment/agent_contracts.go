package environment

// 文件职责：承载无法归属到单一已有业务方法的 MCP 工具契约注释。
// 使用：cmd/mcpgen 扫描本文件的 @MCP 注释生成工具注册表。
// 边界：不实现业务行为，聚合逻辑仍由 Agent 手写 Handler 编排。

// agentAppStatusContract 职责：承载 get_app_status 的工具契约。
// 使用：cmd/mcpgen 读取其 @MCP 注释并绑定到手写 Handler。
// 边界：仅声明工具元数据，不读取配置、环境或开服状态。
// @MCP:tool
// @MCP:name get_app_status
// @MCP:group system
// @MCP:description 获取应用版本、配置状态、资源库计数与无头服务器状态摘要
// @MCP:displayName 查询应用状态
// @MCP:prompt 适用场景：当用户需要「查询应用状态」相关能力时使用。
// @MCP:prompt 使用规则：根据真实返回结果回答，缺少必要参数先向用户询问；不得编造未返回的数据或将历史数据当作当前状态。
// @MCP:domain read
// @MCP:access read
// @MCP:handler toolGetAppStatus
func (service *EnvironmentManagerService) agentAppStatusContract() {}
