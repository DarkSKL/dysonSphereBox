package agent

// 文件职责：注册 AI 助手 Wails 服务实例；使用：根服务组聚合；边界：注册时不访问数据库、不启动 MCP。

// ServiceGroup 职责：聚合 AI 助手绑定服务；使用：根注册器；边界：只保存服务实例。
type ServiceGroup struct {
	// AgentService 职责：暴露 AI 助手配置、会话与任务查询入口；使用：聊天页调用；边界：注册时不初始化 LLM 连接。
	AgentService
	// GameAssistantService 职责：独立游戏规划入口；使用：游戏助手页面；边界：共享模型与工具助手分开管理对话状态。
	GameAssistantService
}

// RegisterServices 返回 AI 助手领域需要绑定给前端的服务实例。
// 职责：向根注册器提供两个助手的实例指针并连接共享依赖；使用：service.RegisterServices 调用；边界：不访问数据库、不启动模型或 MCP。
func (group *ServiceGroup) RegisterServices() []interface{} {
	group.GameAssistantService.shared = &group.AgentService
	group.AgentService.gameControl = &group.GameAssistantService
	return []interface{}{&group.AgentService, &group.GameAssistantService}
}

// Shutdown 职责：按依赖顺序关闭两种助手；使用：应用退出；边界：先取消游戏助手，再关闭共享模型与 MCP。
func (group *ServiceGroup) Shutdown() {
	group.GameAssistantService.shutdown()
	group.AgentService.Shutdown()
}
