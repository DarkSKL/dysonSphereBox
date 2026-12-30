package model

// 文件职责：定义 AI 会话消息的 GORM 持久化模型。
// 使用：由 agent/model/enter.go 注册并随 core.InitDatabase 自动迁移，由 agent/store 追加、裁剪和加载。
// 边界：只保存会话消息内容与展示元数据，不保存模型密钥、请求头或完整蓝图临时缓存。

import "gorm.io/datatypes"

// Message 保存单条 AI 会话消息。
// 职责：持久化用户输入、助手回复、工具结果与系统任务通知，并按写入顺序恢复模型历史。
// 使用：会话消息追加时写入，重启加载时按 SessionID 与自增 ID 排序还原；删除会话时同步清理。
// 边界：运行中临时状态与待发送通知不保存；ToolCalls 只保存前端与模型共用的工具调用摘要 JSON。
type Message struct {
	// ID 职责：本地自增主键；使用：消息插入顺序与裁剪定位；边界：仅数据库内部使用，不返回前端。
	ID uint64 `gorm:"column:id;primaryKey;autoIncrement" json:"-"`
	// Revision 职责：记录消息追加顺序；使用：乱序批次恢复与裁剪；边界：历史零版本按自增主键排序。
	Revision uint64 `gorm:"column:revision;not null;default:0" json:"revision"`
	// MessageID 职责：持久化消息标识；使用：还原前端 ChatMessage.ID 与工具调用关联；边界：创建后不变，不作为跨会话唯一键。
	MessageID string `gorm:"column:message_id;type:varchar(64);not null" json:"messageId"`
	// SessionID 职责：所属会话标识；使用：按会话查询消息与级联清理；边界：对应 agent_sessions.id，带索引。
	SessionID string `gorm:"column:session_id;type:varchar(64);not null;index:idx_agent_messages_session_id" json:"sessionId"`
	// Role 职责：消息角色；使用：区分 user/assistant/tool/notification；边界：保持模型协议角色文本。
	Role string `gorm:"column:role;type:varchar(16);not null" json:"role"`
	// Content 职责：消息正文；使用：前端展示与模型上下文；边界：工具结果与长文本可能已按业务上限裁剪。
	Content string `gorm:"column:content;type:text;not null;default:''" json:"content"`
	// ToolCalls 职责：助手发起的工具调用摘要 JSON；使用：恢复 tool_calls 展示与模型请求；边界：仅 assistant 消息可非空，空值存 NULL。
	ToolCalls datatypes.JSON `gorm:"column:tool_calls;type:text" json:"toolCalls"`
	// ReasoningSignature 职责：保存 Messages 思考块签名；使用：同一渠道后续轮次回传；边界：仅内部模型连续性使用，不返回前端。
	ReasoningSignature string `gorm:"column:reasoning_signature;type:text;not null;default:''" json:"-"`
	// ToolName 职责：工具名称；使用：tool 消息展示与模型历史；边界：仅 tool 消息填写。
	ToolName string `gorm:"column:tool_name;type:varchar(128);not null;default:''" json:"toolName"`
	// ToolCallID 职责：关联的模型工具调用标识；使用：tool 结果回填与展示；边界：仅 tool 消息填写。
	ToolCallID string `gorm:"column:tool_call_id;type:varchar(128);not null;default:''" json:"toolCallId"`
	// IsError 职责：消息是否为错误结果；使用：前端错误样式与模型上下文；边界：false 表示成功或普通消息。
	IsError bool `gorm:"column:is_error;not null;default:false" json:"isError"`
	// Kind 职责：消息语义分类；使用：前端区分用户、过程、工具、最终回复与系统通知；边界：空字符串兼容旧消息。
	Kind string `gorm:"column:kind;type:varchar(32);not null;default:''" json:"kind"`
	// GroupID 职责：所属用户请求组标识；使用：前端聚合一次请求的对话过程；边界：跨重启保留展示，不代表运行中状态。
	GroupID string `gorm:"column:group_id;type:varchar(64);not null;default:''" json:"groupId"`
	// TaskID 职责：关联异步蓝图任务标识；使用：前端任务卡片与通知消息关联；边界：仅任务相关消息填写。
	TaskID string `gorm:"column:task_id;type:varchar(64);not null;default:''" json:"taskId"`
	// Status 职责：消息处理状态；使用：前端展示过程进度与终态；边界：消息级状态，不替代会话运行状态。
	Status string `gorm:"column:status;type:varchar(32);not null;default:''" json:"status"`
	// CreatedAt 职责：消息创建时间戳（毫秒）；使用：展示时间与追加顺序辅助；边界：服务端时间，不由 GORM 自动覆盖。
	CreatedAt int64 `gorm:"column:created_at;not null;autoCreateTime:false" json:"createdAt"`
}

// TableName 指定 AI 会话消息表的固定名称。
// 职责：让 GORM 使用 agent_messages 表名，避免依赖结构体复数推断。
// 使用：AutoMigrate 与 CRUD 操作自动调用。
// 边界：只返回静态常量表名，不访问数据库。
func (Message) TableName() string {
	return "agent_messages"
}
