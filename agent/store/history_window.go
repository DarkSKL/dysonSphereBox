package store

// 文件职责：统一热会话、写回队列与 SQLite 的历史窗口。
// 使用：按版本升序提供轻量消息索引。边界：仅选取原始记录，工具协议和权限由模型请求层复核。

import (
	a "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/model"
)

// HistoryEntry 职责：提取窗口选择所需的元数据；使用：兼容内存和数据库消息；边界：不复制正文与参数。
type HistoryEntry struct {
	Role      string
	Calls     bool
	Important bool
}

// HistoryWindow 职责：保留首尾用户目标及少量任务进展、结论，再补最近记录。
// 使用：按时间升序返回下标；边界：连续工具回执与发起消息同进退，写入中的末组允许继续接收回执。
// 逻辑流：标记目标 => 从后向前识别连续工具块 => 预留有限重要记录 => 按新旧填满余量。
func HistoryWindow(entries []HistoryEntry, limit int) []int {
	limit = min(limit, a.DefaultMaxMessages)
	keep := make([]bool, len(entries))
	for i, e := range entries {
		if e.Role == "user" {
			keep[i] = true
			limit--
			break
		}
	}
	for i := len(entries) - 1; i >= 0; i-- {
		if entries[i].Role == "user" {
			if !keep[i] {
				keep[i] = true
				limit--
			}
			break
		}
	}
	type block struct{ start, end int }
	var recent []block
	notices, tasks, conclusions := 4, 4, 2
	for end := len(entries); end > 0; {
		start := end - 1
		e := entries[start]
		if e.Role == "tool" {
			for start >= 0 && entries[start].Role == "tool" {
				start--
			}
			if start < 0 || entries[start].Role != "assistant" || !entries[start].Calls {
				end = start + 1
				continue
			}
		}
		size := end - start
		if !keep[start] && size <= limit {
			important := false
			if e.Role == "tool" && size <= 8 {
				for _, result := range entries[start+1 : end] {
					important = important || result.Important
				}
			}
			switch {
			case e.Role == "notification" && notices > 0:
				notices--
			case e.Role == "assistant" && !e.Calls && conclusions > 0:
				conclusions--
			case important && tasks > 0:
				tasks--
			default:
				recent = append(recent, block{start, end})
				end = start
				continue
			}
			for i := start; i < end; i++ {
				keep[i] = true
			}
			limit -= size
		}
		end = start
	}
	for _, b := range recent {
		if b.end-b.start <= limit {
			for i := b.start; i < b.end; i++ {
				keep[i] = true
			}
			limit -= b.end - b.start
		}
	}
	var indices []int
	for i, ok := range keep {
		if ok {
			indices = append(indices, i)
		}
	}
	return indices
}

// MessageWindow 职责：选择持久化消息下标；使用：冷加载与写回共用；边界：调用方保证按版本升序排列。
func MessageWindow(rows []model.Message) []int {
	entries := make([]HistoryEntry, len(rows))
	for i, row := range rows {
		entries[i] = HistoryEntry{Role: row.Role, Calls: len(row.ToolCalls) > 2, Important: ImportantHistory(row.TaskID, row.Status, row.IsError)}
	}
	return HistoryWindow(entries, a.DefaultMaxMessages)
}

// ImportantHistory 共享热会话、落盘与模型历史的保留条件。影响优先级，不推断操作终态。
func ImportantHistory(taskID, status string, failed bool) bool {
	return taskID != "" || failed || status == "pending" || status == "approval_required" || status == "unknown" || status == "partial" || status == "running"
}
