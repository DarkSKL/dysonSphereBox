package agent

// 文件职责：注册唯一的主控服务；使用：应用初始化及退出；边界：绑定阶段不访问数据库或挂载插件。

// ServiceGroup 职责：聚合主控智脑；使用：根注册器；边界：所有视图共享同一个 Agent。
type ServiceGroup struct {
	// AgentService 职责：提供共享的会话、设置及工具入口；使用：Wails 绑定；边界：运行资源延迟初始化。
	AgentService
}

// RegisterServices 职责：导出主控门面；使用：应用与生成绑定；边界：插件和 Handler 不对前端直接暴露。
func (group *ServiceGroup) RegisterServices() []interface{} {
	return []interface{}{&group.AgentService}
}

// Shutdown 职责：停止唯一主控服务；使用：桌面退出；边界：游戏桥由应用稍后回收。
func (group *ServiceGroup) Shutdown() { group.AgentService.Shutdown() }
