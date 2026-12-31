package model

// 文件职责：注册 AI 助手领域的本地持久化 GORM 模型。
// 使用：由根 model/enter.go 聚合后交给 core.InitDatabase 自动迁移。
// 边界：只声明与返回模型指针，不执行数据库读写或会话业务逻辑。

// ModelGroup 聚合 AI 助手领域需要自动迁移的数据库模型。
// 职责：收集会话、消息、黑板与游戏动作模型；使用：根模型组调用 RegisterModels；边界：不保存运行器状态。
type ModelGroup struct {
	// Session 职责：保存 AI 会话表模型注册对象；使用：RegisterModels 返回迁移指针；边界：不读写具体会话。
	Session Session
	// Message 职责：保存 AI 会话消息表模型注册对象；使用：RegisterModels 返回迁移指针；边界：不读写具体消息。
	Message Message
	// Blackboard 职责：注册会话黑板；使用：数据库迁移；边界：不保存运行器和模型凭据。
	Blackboard Blackboard
	// GameAction 职责：注册游戏动作台账；使用：自动迁移；边界：仅声明模型。
	GameAction GameAction
}

// RegisterModels 返回 AI 助手领域需要 AutoMigrate 的全部模型指针。
// 职责：交付主控持久化模型给根模型注册器用于建表与迁移。
// 使用：model.RegisterModels 调用。
// 边界：不执行迁移，只返回模型切片。
func (modelGroup *ModelGroup) RegisterModels() []interface{} {
	return []interface{}{
		&modelGroup.Session,
		&modelGroup.Message,
		&modelGroup.Blackboard,
		&modelGroup.GameAction,
		&ContextRecord{}, &LearningUsage{},
	}
}
