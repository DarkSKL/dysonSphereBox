package seed

// 文件职责：注入异步计算入口和任务操作。使用：引擎请求验证通过后提交。边界：会话身份、取消和通知由宿主持有。

import (
	"context"
	"encoding/json"

	"DysonSphereBox/agent/tasks"
	"DysonSphereBox/agent/toolkit"
	svc "DysonSphereBox/service/seed"
)

// Host 职责：向种子工具提供最小任务操作。使用：传递强类型进度及引擎支持的 JSON。边界：不能访问其他会话或主动续轮。
type Host struct {
	Start       func(context.Context, string, string, Progress, json.RawMessage) tasks.TaskResult // Start 交给原会话启动任务并立即返回句柄。
	Get, Cancel func(context.Context, string) (map[string]any, error)                             // Get 查询与取消均由宿主核验原会话身份。
}

// Tools 职责：借用种子服务和宿主。使用：计算前检查依赖。边界：不会接管桌面扫描槽。
type Tools struct {
	Seed *svc.Service // Seed 借用原生种子服务，不使用桌面扫描槽。
	Host Host         // Host 限定主控回调，不暴露内部任务表。
}

// Progress 职责：记录可展示的任务进度。使用：提交初态与接收原生进度。边界：不承载完整星图。
type Progress struct {
	// Stage 职责：任务阶段；使用：查询任务提示生成/筛选；边界：搜索任务可留空。
	Stage string `json:"stage,omitempty"`
	// StartSeed 职责：区间起始八位种子；使用：搜索进度；边界：仅搜索任务。
	StartSeed string `json:"startSeed,omitempty"`
	// EndSeed 职责：区间结束八位种子；使用：搜索进度；边界：仅搜索任务。
	EndSeed string `json:"endSeed,omitempty"`
	// NextSeed 职责：首个尚未确认的八位种子；使用：搜索进度；边界：取消时保留。
	NextSeed string `json:"nextSeed,omitempty"`
	// Queried 职责：已确认种子数量；使用：进度；边界：非负。
	Queried int `json:"queried"`
	// Total 职责：区间总种子数量；使用：进度；边界：非负。
	Total int `json:"total"`
	// MatchedSeedCount 职责：命中种子总数；使用：进度；边界：非负。
	MatchedSeedCount int `json:"matchedSeedCount"`
	// RetainedHitCount 职责：已保留命中种子数量；使用：进度；边界：非负且不超过保留上限。
	RetainedHitCount int `json:"retainedHitCount"`
	// Truncated 职责：命中或结果是否被裁剪；使用：进度；边界：布尔。
	Truncated bool `json:"truncated"`
}

// ready 职责：校验后台依赖。使用：合法参数才检查服务。边界：缺失依赖时不创建任务。
func (s Tools) ready() toolkit.AdaptOptions {
	return toolkit.AdaptOptions{Ready: toolkit.Require(s.Seed != nil && s.Host.Start != nil, "种子计算服务不可用")}
}

// ToolGetSeedTask 职责：查询任务摘要。使用：按任务号查回。边界：宿主复核归属。
func (s Tools) ToolGetSeedTask() toolkit.Handler {
	return tasks.ByID(toolkit.AdaptOptions{}, s.Host.Get)
}

// ToolCancelSeedTask 职责：停止原任务。使用：按任务号发送取消。边界：区间搜索仍保留已确认结果。
func (s Tools) ToolCancelSeedTask() toolkit.Handler {
	return tasks.ByID(toolkit.AdaptOptions{}, s.Host.Cancel)
}
