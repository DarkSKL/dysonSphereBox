package agent

// 文件职责：维护种子任务的进程内状态。使用：创建、更新、取消和淘汰。边界：只修改任务数据，外部通知在锁外完成。

import (
	agentConstant "DysonSphereBox/agent/constant"
	seedtools "DysonSphereBox/agent/tools/seed"
	"context"
	"encoding/json"
	"sync"
	"time"
)

// seedTaskStore 管理内存种子任务集合。
// 使用：AgentService.seedTasks；边界：容量与 TTL 由 agent/constant 常量控制。
type seedTaskStore struct {
	mu       sync.Mutex
	tasks    map[string]*seedTask
	order    []string
	retired  []seedTask
	releases []context.CancelFunc // 在当前临界区结束时交还的任务取消函数。
}

// releaseLocked 职责：在解锁后统一撤销已淘汰的后台任务；使用：清理和退出；边界：取消回调可安全重入任务存储。
func (store *seedTaskStore) releaseLocked() {
	releases := store.releases
	store.releases = nil
	store.mu.Unlock()
	for _, stop := range releases {
		stop()
	}
}

// retiredCopyLocked 职责：冻结移出任务；使用：容量和过期清理；边界：取消由解锁后的回调完成。
func (store *seedTaskStore) retiredCopyLocked(task *seedTask, reason string) {
	if !task.terminal() {
		now := time.Now().UnixMilli()
		task.Status = agentConstant.TaskCanceled
		task.Canceled = true
		task.Message = reason
		task.UpdatedAt = now
		task.Revision++
	}
	if task.cancel != nil {
		store.releases = append(store.releases, task.cancel)
		task.cancel = nil
	}
	finalizeSeedTerminalLocked(task)
	store.retired = append(store.retired, *task)
	if len(store.retired) > agentConstant.TaskNoticeRetention {
		store.retired = store.retired[len(store.retired)-agentConstant.TaskNoticeRetention:]
	}
}

// cleanupLocked 职责：按生存期淘汰并压缩顺序表；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) cleanupLocked(now int64) {
	ttlMs := int64(agentConstant.SeedTaskTTLSeconds) * 1000
	for id, task := range store.tasks {
		base := task.UpdatedAt
		if task.FinishedAt > 0 {
			base = task.FinishedAt
		}
		if now-base > ttlMs {
			store.retiredCopyLocked(task, "种子任务已过期")
			delete(store.tasks, id)
		}
	}
	kept := store.order[:0]
	for _, id := range store.order {
		if _, ok := store.tasks[id]; ok {
			kept = append(kept, id)
		}
	}
	store.order = kept
}

// add 职责：登记新任务并处理容量淘汰；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) add(task *seedTask) {
	now := time.Now().UnixMilli()
	task.CreatedAt, task.UpdatedAt = now, now
	task.Revision = 1
	store.mu.Lock()
	defer store.releaseLocked()
	if store.tasks == nil {
		store.tasks = make(map[string]*seedTask)
	}
	store.cleanupLocked(now)
	for len(store.order) >= agentConstant.MaxSeedTasks {
		oldest := store.order[0]
		store.order = store.order[1:]
		if oldTask, ok := store.tasks[oldest]; ok {
			store.retiredCopyLocked(oldTask, "任务已被新的种子任务淘汰")
			delete(store.tasks, oldest)
		}
	}
	store.tasks[task.ID] = task
	store.order = append(store.order, task.ID)
}

// get 职责：读取当前任务副本；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) get(id string) (seedTask, bool) {
	store.mu.Lock()
	defer store.releaseLocked()
	store.cleanupLocked(time.Now().UnixMilli())
	task, ok := store.tasks[id]
	if !ok {
		return seedTask{}, false
	}
	view := *task
	return view, true
}

// update 职责：更新非终态内存字段；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) update(id string, fn func(task *seedTask)) bool {
	store.mu.Lock()
	defer store.releaseLocked()
	task, ok := store.tasks[id]
	if !ok {
		return false
	}
	if task.terminal() {
		return false
	}
	fn(task)
	task.UpdatedAt = time.Now().UnixMilli()
	task.Revision++
	if task.terminal() {
		finalizeSeedTerminalLocked(task)
	}
	return true
}

// complete 职责：冻结成功或有部分结果的取消状态；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) complete(id string, result json.RawMessage, summary string, message string, progress *seedtools.Progress) bool {
	store.mu.Lock()
	defer store.releaseLocked()
	task, ok := store.tasks[id]
	if !ok || task.terminal() {
		return false
	}
	if len(result) > 0 {
		copied := make(json.RawMessage, len(result))
		copy(copied, result)
		task.Result = copied
	}
	task.Status = agentConstant.TaskSucceeded
	task.Message = message
	if progress != nil {
		task.Progress = seedTaskProgressOrZero(*progress)
	}
	if task.Canceled {
		task.Status = agentConstant.TaskCanceled
		task.Message = "已取消种子搜索，已保留部分结果"
		task.Progress.Stage = "canceled"
	}
	if summary != "" {
		task.Summary = summary
	}
	if task.Kind == agentConstant.SeedTaskKindQuery {
		task.Progress.Stage = "completed"
	}
	task.UpdatedAt = time.Now().UnixMilli()
	task.Revision++
	finalizeSeedTerminalLocked(task)
	return true
}

// fail 职责：冻结失败及取消状态；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) fail(id string, message string, protocol bool) bool {
	store.mu.Lock()
	defer store.releaseLocked()
	task, ok := store.tasks[id]
	if !ok || task.terminal() {
		return false
	}
	task.Status = agentConstant.TaskFailed
	task.Message = message
	task.ProtocolFailed = protocol
	if task.Canceled {
		task.Status = agentConstant.TaskCanceled
		task.Message = "已取消种子搜索，未能取回部分结果：" + message
		task.ProtocolFailed = false
		task.Progress.Stage = "canceled"
	}
	task.UpdatedAt = time.Now().UnixMilli()
	task.Revision++
	finalizeSeedTerminalLocked(task)
	return true
}

// cancel 职责：标记取消并在锁外中止计算；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) cancel(id string) (bool, bool) {
	store.mu.Lock()
	task, ok := store.tasks[id]
	if !ok {
		store.mu.Unlock()
		return false, false
	}
	if task.terminal() || task.Canceled {
		store.mu.Unlock()
		return true, false
	}
	now := time.Now().UnixMilli()
	task.Canceled = true
	task.Message = "正在整理已命中的种子"
	task.UpdatedAt = now
	task.Revision++
	cancel := task.cancel
	task.cancel = nil
	if task.Kind != agentConstant.SeedTaskKindSearch || task.done == nil {
		task.Status = agentConstant.TaskCanceled
		task.Message = "已取消种子任务"
		task.FinishedAt = now
		finalizeSeedTerminalLocked(task)
	}
	store.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return true, true
}

// cancelAll 职责：停止所有未完成计算；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) cancelAll() []string {
	store.mu.Lock()
	defer store.releaseLocked()
	now := time.Now().UnixMilli()
	canceled := make([]string, 0)
	for id, task := range store.tasks {
		if task.terminal() {
			continue
		}
		task.Status = agentConstant.TaskCanceled
		task.Canceled = true
		task.Message = "应用正在关闭，种子任务已取消"
		task.UpdatedAt = now
		task.FinishedAt = now
		task.Revision++
		if task.cancel != nil {
			store.releases = append(store.releases, task.cancel)
			task.cancel = nil
		}
		finalizeSeedTerminalLocked(task)
		canceled = append(canceled, id)
	}
	return canceled
}

// takeRetired 职责：转交尚未推送的淘汰记录；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) takeRetired() []seedTask {
	store.mu.Lock()
	defer store.releaseLocked()
	if len(store.retired) == 0 {
		return nil
	}
	result := make([]seedTask, len(store.retired))
	copy(result, store.retired)
	store.retired = nil
	return result
}

// claimNotification 职责：按修订号认领一次通知；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) claimNotification(id string) (seedTask, bool) {
	store.mu.Lock()
	defer store.releaseLocked()
	task, ok := store.tasks[id]
	if !ok {
		return seedTask{}, false
	}
	if task.NotifiedTerminal {
		return seedTask{}, false
	}
	if task.Revision <= task.NotifiedRevision {
		return seedTask{}, false
	}
	task.NotifiedRevision = task.Revision
	if task.TerminalSnapshot != nil {
		task.NotifiedTerminal = true
	}
	return *task, true
}

// list 职责：按创建顺序读取任务副本；使用：种子任务生命周期；边界：不在任务锁内通知会话或 UI。
func (store *seedTaskStore) list() []seedTask {
	store.mu.Lock()
	defer store.releaseLocked()
	store.cleanupLocked(time.Now().UnixMilli())
	result := make([]seedTask, 0, len(store.order))
	for _, id := range store.order {
		if task, ok := store.tasks[id]; ok {
			result = append(result, *task)
		}
	}
	return result
}
