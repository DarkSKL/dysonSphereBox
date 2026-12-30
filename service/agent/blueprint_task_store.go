package agent

// 文件职责：维护蓝图任务的进程内状态。使用：创建、更新、取消和淘汰。边界：只修改任务数据，外部通知在锁外完成。

import (
	agentConstant "DysonSphereBox/agent/constant"
	"time"
)

// releaseLocked 职责：释放内存锁后终止底层计算；使用：取消、淘汰与退出；边界：不在任务锁内执行回调。
func (store *blueprintTaskStore) releaseLocked() {
	releases := store.releases
	store.releases = nil
	store.mu.Unlock()
	for _, cancel := range releases {
		cancel()
	}
}

// interruptLocked 职责：登记一次实际生成取消；使用：原子移交取消句柄；边界：重复触发不重复回调。
func (store *blueprintTaskStore) interruptLocked(task *blueprintTask) {
	if task.cancel != nil {
		store.releases = append(store.releases, task.cancel)
		task.cancel = nil
	}
}

// retireLocked 将任务从在线集合移除并放入待通知队列。
// 使用：过期清理与容量淘汰；边界：活跃任务先标记取消并冻结终态；不保留完整蓝图文本。
func (store *blueprintTaskStore) retireLocked(task *blueprintTask, reason string) {
	if !task.terminal() {
		now := time.Now().UnixMilli()
		task.Status = agentConstant.TaskCanceled
		task.Canceled = true
		store.interruptLocked(task)
		task.Message = reason
		task.Blueprint = ""
		task.SaveError = ""
		task.UpdatedAt = now
		task.Revision++
	}
	task.Blueprint = ""
	finalizeTerminalLocked(task)
	if task.Status == agentConstant.TaskCanceled && task.Message == "" {
		task.Message = reason
	}
	store.retired = append(store.retired, *task)
	if len(store.retired) > agentConstant.TaskNoticeRetention {
		store.retired = store.retired[len(store.retired)-agentConstant.TaskNoticeRetention:]
	}
}

// takeRetired 取出并清空待通知的淘汰/过期任务。
// 使用：AgentService 发送过期或淘汰通知并清理监听；边界：返回副本。
func (store *blueprintTaskStore) takeRetired() []blueprintTask {
	store.mu.Lock()
	defer store.releaseLocked()
	if len(store.retired) == 0 {
		return nil
	}
	result := make([]blueprintTask, len(store.retired))
	copy(result, store.retired)
	store.retired = nil
	return result
}

// claimNotification 领取一次待发送的任务状态通知。
// 使用：emitTaskUpdated；边界：同一 revision 只发送一次，终态通知只发送一次，保存重试不重发终态。
func (store *blueprintTaskStore) claimNotification(id string) (blueprintTask, bool) {
	store.mu.Lock()
	defer store.releaseLocked()
	task, ok := store.tasks[id]
	if !ok {
		return blueprintTask{}, false
	}
	if task.NotifiedTerminal {
		return blueprintTask{}, false
	}
	if task.Revision <= task.NotifiedRevision {
		return blueprintTask{}, false
	}
	task.NotifiedRevision = task.Revision
	if task.TerminalSnapshot != nil {
		task.NotifiedTerminal = true
	}
	return *task, true
}

// cleanupLocked 清理超过 TTL 的任务。
// 使用：在持有 store.mu 时调用；边界：终态任务按 FinishedAt 计算，运行中任务按 UpdatedAt 计算；移除前放入待通知队列。
func (store *blueprintTaskStore) cleanupLocked(now int64) {
	ttlMs := int64(agentConstant.BlueprintTaskTTLSeconds) * 1000
	for id, task := range store.tasks {
		base := task.UpdatedAt
		if task.FinishedAt > 0 {
			base = task.FinishedAt
		}
		if now-base > ttlMs {
			store.retireLocked(task, "任务已过期")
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

// add 登记新任务并淘汰最旧任务。
// 使用：start_blueprint_generation；边界：容量上限为 MaxBlueprintTasks，被淘汰任务结果不可再查询。
func (store *blueprintTaskStore) add(task *blueprintTask) {
	now := time.Now().UnixMilli()
	task.CreatedAt, task.UpdatedAt = now, now
	store.mu.Lock()
	defer store.releaseLocked()
	if store.tasks == nil {
		store.tasks = map[string]*blueprintTask{}
	}
	store.cleanupLocked(now)
	for len(store.order) >= agentConstant.MaxBlueprintTasks {
		oldest := store.order[0]
		store.order = store.order[1:]
		if oldTask, ok := store.tasks[oldest]; ok {
			store.retireLocked(oldTask, "任务已被新的蓝图任务淘汰")
			delete(store.tasks, oldest)
		}
	}
	task.Revision = 1
	store.tasks[task.ID] = task
	store.order = append(store.order, task.ID)
}

// get 查询任务副本。
// 使用：get_blueprint_generation、保存与取消前检查；边界：清理过期任务后返回；不存在返回 false。
func (store *blueprintTaskStore) get(id string) (blueprintTask, bool) {
	store.mu.Lock()
	defer store.releaseLocked()
	store.cleanupLocked(time.Now().UnixMilli())
	task, ok := store.tasks[id]
	if !ok {
		return blueprintTask{}, false
	}
	return *task, true
}

// update 在锁内修改任务。
// 使用：后台生成流程与保存流程；边界：任务不存在或已进入终态时跳过修改并返回 false。
func (store *blueprintTaskStore) update(id string, fn func(task *blueprintTask)) bool {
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
		task.FinishedAt = task.UpdatedAt
		finalizeTerminalLocked(task)
	}
	return true
}

// cancel 标记任务取消并释放蓝图文本。
// 使用：cancel_blueprint_generation 与启动新生成时取消旧任务；边界：中止生成并丢弃迟到的结果。
func (store *blueprintTaskStore) cancel(id string) (bool, bool) {
	store.mu.Lock()
	defer store.releaseLocked()
	task, ok := store.tasks[id]
	if !ok {
		return false, false
	}
	if task.terminal() {
		return true, false
	}
	now := time.Now().UnixMilli()
	task.Status = agentConstant.TaskCanceled
	task.Canceled = true
	store.interruptLocked(task)
	task.Message = "已取消蓝图任务"
	task.Blueprint = ""
	task.SaveError = ""
	task.UpdatedAt = now
	task.FinishedAt = now
	task.Revision++
	finalizeTerminalLocked(task)
	return true, true
}

// cancelAll 取消所有未结束任务并返回受影响的任务 ID。
// 使用：启动新蓝图生成前与 Shutdown 调用；边界：新生成开始后工厂引擎会终止上一次生成。
func (store *blueprintTaskStore) cancelAll() []string {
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
		store.interruptLocked(task)
		task.Message = "已被新的蓝图生成任务取消"
		task.Blueprint = ""
		task.SaveError = ""
		task.UpdatedAt = now
		task.FinishedAt = now
		task.Revision++
		finalizeTerminalLocked(task)
		canceled = append(canceled, id)
	}
	return canceled
}

// recordSave 记录蓝图保存结果。
// 使用：后台自动保存与 save_generated_blueprint 重试；边界：仅允许对 succeeded/saving 且未取消的任务生效；成功时释放蓝图文本。
func (store *blueprintTaskStore) recordSave(id string, itemID string, saveErr string, name string, parentID string) (blueprintTask, bool) {
	store.mu.Lock()
	defer store.releaseLocked()
	task, ok := store.tasks[id]
	if !ok {
		return blueprintTask{}, false
	}
	if task.Canceled || (task.Status != agentConstant.TaskSucceeded && task.Status != agentConstant.TaskSaving) {
		return blueprintTask{}, false
	}
	now := time.Now().UnixMilli()
	wasTerminal := task.TerminalSnapshot != nil || task.FinishedAt > 0
	if name != "" {
		task.SaveName = name
	}
	if parentID != "" {
		task.ParentID = parentID
	}
	task.Status = agentConstant.TaskSucceeded
	if saveErr == "" {
		task.Saved = true
		task.BlueprintItemID = itemID
		task.SaveError = ""
		task.Blueprint = ""
		task.Message = "蓝图生成完成并已保存到资源库"
	} else {
		task.Saved = false
		task.SaveError = saveErr
		task.Message = "蓝图生成成功，但保存失败：" + saveErr
	}
	task.UpdatedAt = now
	task.Revision++
	if !wasTerminal {
		task.FinishedAt = now
		finalizeTerminalLocked(task)
	}
	return *task, true
}

// list 返回任务副本列表。
// 使用：ListBlueprintTasks 与聊天页刷新；边界：先清理过期任务，按创建顺序返回。
func (store *blueprintTaskStore) list() []blueprintTask {
	store.mu.Lock()
	defer store.releaseLocked()
	store.cleanupLocked(time.Now().UnixMilli())
	result := make([]blueprintTask, 0, len(store.order))
	for _, id := range store.order {
		if task, ok := store.tasks[id]; ok {
			result = append(result, *task)
		}
	}
	return result
}
