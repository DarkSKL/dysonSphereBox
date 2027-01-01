package agent

// 文件职责：定义种子任务对外 DTO（供 Wails 前端任务卡片使用）。
// 使用：GetSeedTask/ListSeedTasks 返回；边界：不包含完整星图或原始 Worker 数据。

// SeedTaskProgressDTO 描述种子任务的进度摘要。
type SeedTaskProgressDTO struct {
	Stage            string `json:"stage,omitempty"`
	StartSeed        string `json:"startSeed,omitempty"`
	EndSeed          string `json:"endSeed,omitempty"`
	NextSeed         string `json:"nextSeed,omitempty"`
	Queried          int    `json:"queried"`
	Total            int    `json:"total"`
	MatchedSeedCount int    `json:"matchedSeedCount"`
	RetainedHitCount int    `json:"retainedHitCount"`
	Truncated        bool   `json:"truncated"`
}

// SeedTaskDTO 描述一个异步种子查询任务的摘要。
type SeedTaskDTO struct {
	TaskID     string              `json:"taskId"`
	Kind       string              `json:"kind"`
	Status     string              `json:"status"`
	Message    string              `json:"message"`
	Summary    string              `json:"summary,omitempty"`
	Error      string              `json:"error,omitempty"`
	Progress   SeedTaskProgressDTO `json:"progress"`
	CreatedAt  int64               `json:"createdAt"`
	UpdatedAt  int64               `json:"updatedAt"`
	FinishedAt int64               `json:"finishedAt,omitempty"`
}
