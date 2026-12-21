package agent

// 文件职责：注册 AI 助手 Wails 服务实例；使用：根服务组聚合；边界：注册时不访问数据库、不启动 MCP。

// ServiceGroup 职责：聚合 AI 助手绑定服务；使用：根注册器；边界：只保存服务实例。
type ServiceGroup struct {
	// AgentService 职责：暴露 AI 助手配置、会话与任务查询入口；使用：聊天页调用；边界：注册时不初始化 LLM 连接。
	AgentService
}

// RegisterServices 返回 AI 助手领域需要绑定给前端的服务实例。
// 职责：向根注册器提供 AgentService 指针；使用：service.RegisterServices 调用；边界：不执行初始化或业务调用。
func (group *ServiceGroup) RegisterServices() []interface{} {
	return []interface{}{&group.AgentService}
}
