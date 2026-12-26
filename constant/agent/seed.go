package agent

// 文件职责：定义地图种子异步查询任务的种类、容量、TTL、进度节流与前端事件常量。
// 使用：service/agent/seed_tasks.go、tools_seed.go 与前端任务卡片；边界：只定义常量，不保存任务状态。

const (
	// SeedTaskKindSearch 职责：种子区间搜索任务种类；使用：任务视图与前端卡片；边界：与前端 seedSearch 一致。
	SeedTaskKindSearch = "seedSearch"
	// SeedTaskKindQuery 职责：指定种子星系查询任务种类；使用：任务视图与前端卡片；边界：与前端 seedQuery 一致。
	SeedTaskKindQuery = "seedQuery"
	// EventSeedTaskUpdated 职责：种子任务变化事件名；使用：聊天页刷新任务卡片；边界：载荷只含 taskId。
	EventSeedTaskUpdated = "agent:seedTaskUpdated"
	// MaxSeedTasks 职责：内存中保留的种子任务上限；使用：任务登记时淘汰最旧任务；边界：与蓝图任务容量接近。
	MaxSeedTasks = 8
	// SeedTaskTTLSeconds 职责：种子任务终态保留秒数；使用：任务查询前清理过期记录；边界：过期后返回任务不存在。
	SeedTaskTTLSeconds = 30 * 60
	// SeedTaskPollIntervalMs 职责：种子任务句柄建议轮询间隔毫秒；使用：CreateTaskResult/Task；边界：主路径依赖主动通知。
	SeedTaskPollIntervalMs = 2000
	// SeedTaskProgressThrottleMs 职责：前端上报任务进度与 Go 推送状态的节流间隔；使用：seed task 进度更新；边界：终态不受节流。
	SeedTaskProgressThrottleMs = 1000
)
