package agent

// 文件职责：启动、取消和查询种子任务。使用：主控会话和任务卡片。边界：后台进度只归发起会话。

import (
	agentConstant "DysonSphereBox/agent/constant"
	agentTasks "DysonSphereBox/agent/tasks"
	seedtools "DysonSphereBox/agent/tools/seed"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// startSeedTask 职责：创建后台任务与回调归属；使用：两类种子请求；边界：模型续轮不会中止已接受的任务。
func (s *AgentService) startSeedTask(ctx context.Context, kind, message string, progress seedtools.Progress, payload json.RawMessage) agentTasks.TaskResult {
	taskContext, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	taskID := s.nextID("seed")
	ownerSessionID := agentTasks.AgentSessionIDFromContext(ctx)

	s.seedTasks.add(&seedTask{
		ID:             taskID,
		Kind:           kind,
		Status:         agentConstant.TaskQueued,
		Message:        message,
		Progress:       seedTaskProgressOrZero(progress),
		OwnerSessionID: ownerSessionID,

		cancel: cancel,
		done:   done,
	})
	s.registerTaskNotice(taskID, ownerSessionID, agentTasks.AgentGroupIDFromContext(ctx), agentTasks.AgentToolNameFromContext(ctx))
	s.emitSeedTaskUpdated(taskID)
	current, exists := s.seedTasks.get(taskID)
	if !exists {
		current = seedTask{ID: taskID, Kind: kind, Status: agentConstant.TaskQueued, Message: message, Progress: progress, OwnerSessionID: ownerSessionID}
	}
	go func() {
		defer close(done)
		s.runSeedTask(taskContext, cancel, taskID, kind, payload)
	}()
	return agentTasks.TaskResult{Task: current.toTaskDetailed()}
}

// runSeedTask 职责：在任务上下文执行查询；使用：任务启动后；边界：撤权或取消时中断实际计算。
func (s *AgentService) runSeedTask(ctx context.Context, cancel context.CancelFunc, taskID, kind string, payload json.RawMessage) {
	defer cancel()
	defer func() {
		if recovered := recover(); recovered != nil {
			if s.seedTasks.fail(taskID, fmt.Sprintf("种子任务异常：%v", recovered), true) {
				s.emitSeedTaskUpdated(taskID)
			}
		}
	}()
	if _, ok := s.seedTasks.get(taskID); !ok {
		return
	}
	if ctx.Err() != nil && kind != agentConstant.SeedTaskKindSearch {
		return
	}
	runningMessage := "正在搜索种子区间"
	if kind == agentConstant.SeedTaskKindQuery {
		runningMessage = "正在生成星系"
	}
	if !s.seedTasks.update(taskID, func(task *seedTask) {
		task.Status = agentConstant.TaskRunning
		if !task.Canceled {
			task.Message = runningMessage
		}
		if task.Kind == agentConstant.SeedTaskKindQuery {
			task.Progress.Stage = "generating"
		}
	}) {
		return
	}
	s.emitSeedTaskUpdated(taskID)
	progressCallback := func(raw json.RawMessage) {
		s.applySeedTaskProgress(taskID, raw)
	}
	result, err := s.Deps.Seed.ExecuteMCP(ctx, kind, payload, progressCallback)
	if err != nil {
		if s.seedTasks.fail(taskID, err.Error(), false) {
			s.emitSeedTaskUpdated(taskID)
		}
		return
	}
	trimmed := bytes.TrimSpace(result)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		if s.seedTasks.fail(taskID, "种子计算结果不是合法 JSON", false) {
			s.emitSeedTaskUpdated(taskID)
		}
		return
	}
	var summaryPayload struct {
		Summary  string              `json:"summary"`
		Progress *seedtools.Progress `json:"progress"`
	}
	_ = json.Unmarshal(trimmed, &summaryPayload)
	message := "种子搜索完成"
	if kind == agentConstant.SeedTaskKindQuery {
		message = "星系查询完成"
	}
	if !s.seedTasks.complete(taskID, trimmed, summaryPayload.Summary, message, summaryPayload.Progress) {
		return
	}
	s.emitSeedTaskUpdated(taskID)
}

// applySeedTaskProgress 职责：更新进度摘要；使用：底层搜索通知；边界：终态不可回写。
func (s *AgentService) applySeedTaskProgress(taskID string, raw json.RawMessage) {
	var progress seedtools.Progress
	if err := json.Unmarshal(raw, &progress); err != nil {
		return
	}
	progress = seedTaskProgressOrZero(progress)
	message := "正在搜索种子区间"
	switch progress.Stage {
	case "generating":
		message = "正在生成星系"
	case "filtering":
		message = "正在筛选星系内容"
	case "completed":
		message = "处理完成"
	}
	changed := s.seedTasks.update(taskID, func(task *seedTask) {
		if task.Kind == agentConstant.SeedTaskKindSearch {
			if progress.Stage == "" {
				progress.Stage = task.Progress.Stage
			}
			if progress.StartSeed == "" {
				progress.StartSeed = task.Progress.StartSeed
			}
			if progress.EndSeed == "" {
				progress.EndSeed = task.Progress.EndSeed
			}
			if progress.Total == 0 {
				progress.Total = task.Progress.Total
			}
		}
		task.Progress = progress
		if !task.Canceled {
			task.Message = message
		}
	})
	if changed {
		s.emitSeedTaskUpdated(taskID)
	}
}

// getSeedTask 职责：查询异步种子任务摘要。使用：种子适配器的宿主回调。边界：操作前复核会话归属。
func (s *AgentService) getSeedTask(ctx context.Context, taskID string) (map[string]any, error) {
	task, ok := s.seedTasks.get(taskID)
	s.processRetiredSeedTasks()
	if !ok || !task.visibleToContext(ctx) {
		return nil, errors.New("种子任务不存在或已过期")
	}
	return task.taskView(), nil
}

// cancelSeedTask 职责：取消异步种子任务并等候已确认结果。使用：种子适配器的宿主回调。边界：操作前复核会话归属。
func (s *AgentService) cancelSeedTask(ctx context.Context, taskID string) (map[string]any, error) {
	task, ok := s.seedTasks.get(taskID)
	if !ok || !task.visibleToContext(ctx) {
		return nil, errors.New("种子任务不存在或已过期")
	}
	if _, changed := s.seedTasks.cancel(taskID); changed {
		s.emitSeedTaskUpdated(taskID)
	}
	if task.Kind == agentConstant.SeedTaskKindSearch && !task.terminal() && task.done != nil {
		select {
		case <-task.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	updated, ok := s.seedTasks.get(taskID)
	if !ok {
		return nil, errors.New("种子任务不存在或已过期")
	}
	return updated.taskView(), nil
}

// GetSeedTask 返回前端任务卡片使用的种子任务摘要。
// 使用：聊天页任务事件刷新；边界：不返回完整结果 JSON，只返回摘要与进度。
func (s *AgentService) GetSeedTask(taskID string) (SeedTaskDTO, error) {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return SeedTaskDTO{}, errors.New("任务 ID 不能为空")
	}
	task, ok := s.seedTasks.get(taskID)
	s.processRetiredSeedTasks()
	if !ok {
		return SeedTaskDTO{}, errors.New("种子任务不存在或已过期")
	}
	dto := task.taskDTO()
	if task.Status == agentConstant.TaskFailed || task.ProtocolFailed {
		dto.Error = task.Message
	}
	return dto, nil
}

// ListSeedTasks 返回当前内存中的种子任务摘要列表。
// 使用：聊天页挂载/激活恢复任务卡片；边界：最多保留当前容量上限的任务。
func (s *AgentService) ListSeedTasks() []SeedTaskDTO {
	tasks := s.seedTasks.list()
	s.processRetiredSeedTasks()
	result := make([]SeedTaskDTO, 0, len(tasks))
	for _, task := range tasks {
		dto := task.taskDTO()
		if task.Status == agentConstant.TaskFailed || task.ProtocolFailed {
			dto.Error = task.Message
		}
		result = append(result, dto)
	}
	return result
}

// visibleToContext 职责：校验任务原会话；使用：查询与取消前；边界：不能跨会话读取种子结果。
func (task seedTask) visibleToContext(ctx context.Context) bool {
	sessionID := agentTasks.AgentSessionIDFromContext(ctx)
	if task.OwnerSessionID == "" {
		return true
	}
	return sessionID == task.OwnerSessionID
}
