package model

// 文件职责：定义 AI 助手的会话持久化模型。
// 使用：由 agent/model/enter.go 注册并在 core.InitDatabase 的 AutoMigrate 中建表，由 agent/store 读写。
// 边界：只描述会话表结构与排序字段，不保存运行中的取消函数、自动恢复排队或待合并任务通知。

// Session 保存一条 AI 聊天会话的持久化元数据。
// 职责：记录会话标题、自动命名标记与创建/更新时间，供重启后恢复会话列表。
// 使用：AgentService 首次加载会话及创建、更新会话元数据时通过 agent/store 写入。
// 边界：运行状态 running/status、取消上下文与自动恢复计数属于进程内状态，不写入本表。
type Session struct {
	// AssistantType 职责：固定工具边界；使用：会话恢复；边界：旧记录归入盒子。
	AssistantType string `gorm:"column:assistant_type;type:varchar(16);not null;default:box" json:"assistantType"`
	// ID 职责：保存会话标识；使用：消息关联与前端定位；边界：进程内生成后保持不变，作为主键。
	ID string `gorm:"column:id;type:varchar(64);primaryKey" json:"id"`
	// Generation 职责：隔离会话代次；使用：恢复后拒绝旧实例消息；边界：历史行从零迁移。
	Generation uint64 `gorm:"column:generation;not null;default:0" json:"generation"`
	// Revision 职责：记录最后持久化版本；使用：合并异步写回；边界：短暂的流式预览不单独落盘。
	Revision uint64 `gorm:"column:revision;not null;default:0" json:"revision"`
	// Title 职责：保存会话标题；使用：会话列表与聊天页标题展示；边界：最多 60 个字符，首条用户消息可自动替换占位标题。
	Title string `gorm:"column:title;type:varchar(255);not null;default:''" json:"title"`
	// AutoTitle 职责：标记标题是否仍为占位标题；使用：重启后首条用户消息继续自动命名；边界：显式创建带标题的会话时为 false。
	AutoTitle bool `gorm:"column:auto_title;not null;default:false" json:"autoTitle"`
	// SystemPromptSent 职责：兼容历史会话标记；使用：记录曾构造提示词；边界：不影响每轮发送。
	SystemPromptSent bool `gorm:"column:system_prompt_sent;not null;default:false" json:"systemPromptSent"`
	// CreatedAt 职责：保存创建时间戳（毫秒）；使用：恢复会话创建顺序与 DTO 展示；边界：服务端生成，不由 GORM 自动覆盖。
	CreatedAt int64 `gorm:"column:created_at;not null;autoCreateTime:false" json:"createdAt"`
	// UpdatedAt 职责：保存最近更新时间戳（毫秒）；使用：会话列表排序与恢复；边界：每次追加消息刷新，带索引，不由 GORM 自动覆盖。
	UpdatedAt int64 `gorm:"column:updated_at;not null;autoUpdateTime:false;index:idx_agent_sessions_updated" json:"updatedAt"`
}

// TableName 指定 AI 会话表的固定名称。
// 职责：让 GORM 使用 agent_sessions 表名，避免依赖结构体复数推断。
// 使用：AutoMigrate 与 CRUD 操作自动调用。
// 边界：只返回静态常量表名，不访问数据库。
func (Session) TableName() string {
	return "agent_sessions"
}
