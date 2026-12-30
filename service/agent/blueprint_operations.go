package agent

// 文件职责：管理已校验的蓝图任务、归属与通知。使用：作为蓝图工具的宿主回调。边界：不解码模型参数，任务内容不暴露给其他会话。

import (
	"context"
	"errors"
	"strings"

	agentConstant "DysonSphereBox/agent/constant"
	agentTasks "DysonSphereBox/agent/tasks"
	"DysonSphereBox/agent/tools/blueprint"
)

// startBlueprintTask 职责：登记任务并启动异步生成。使用：蓝图适配器准备好请求后调用。边界：先取消旧任务，已受理的计算由独立上下文管理。
// 逻辑流：复核调用、释放前一生成槽、记录通知归属、推送初始状态并返回句柄。
func (s *AgentService) startBlueprintTask(ctx context.Context, job blueprint.Job) (agentTasks.TaskResult, error) {
	if err := ctx.Err(); err != nil {
		return agentTasks.TaskResult{}, err
	}
	for _, canceledID := range s.tasks.cancelAll() {
		s.emitTaskUpdated(canceledID)
	}
	id := s.nextID("task")
	taskCtx, cancel := context.WithCancel(context.Background())
	owner := agentTasks.AgentSessionIDFromContext(ctx)
	initial := blueprintTask{ID: id, PlanID: job.PlanID, Name: job.Request.Name, SaveName: job.SaveName, ParentID: job.ParentID, Mode: job.Request.Mode, Density: job.Request.Density, Status: agentConstant.TaskQueued, Message: "已创建蓝图生成任务", OwnerSessionID: owner}
	item := initial
	item.cancel = cancel
	s.tasks.add(&item)
	s.registerTaskNotice(id, owner, agentTasks.AgentGroupIDFromContext(ctx), agentTasks.AgentToolNameFromContext(ctx))
	s.emitTaskUpdated(id)
	current, ok := s.tasks.get(id)
	if !ok {
		current = initial
	}
	result := agentTasks.TaskResult{Task: current.toTaskDetailed()}
	go func() {
		defer cancel()
		s.runBlueprintGeneration(taskCtx, id, job.Request, job.SaveName, job.ParentID)
	}()
	return result, nil
}

// blueprintJob 职责：查询任务摘要。使用：查回工具。边界：不可见与不存在的任务统一拒绝。
func (s *AgentService) blueprintJob(ctx context.Context, taskID string) (map[string]any, error) {
	task, ok := s.tasks.get(taskID)
	s.processRetiredTasks()
	if !ok || !task.visibleToContext(ctx) {
		return nil, errors.New("蓝图任务不存在或已过期")
	}
	return task.taskView(), nil
}

// cancelBlueprintJob 职责：取消当前会话的生成。使用：按原任务号取消。边界：只在状态改变后通知。
func (s *AgentService) cancelBlueprintJob(ctx context.Context, taskID string) (map[string]any, error) {
	task, ok := s.tasks.get(taskID)
	if !ok || !task.visibleToContext(ctx) {
		return nil, errors.New("蓝图任务不存在或已过期")
	}
	_, changed := s.tasks.cancel(taskID)
	if changed {
		s.emitTaskUpdated(taskID)
	}
	updated, ok := s.tasks.get(taskID)
	if !ok {
		return nil, errors.New("蓝图任务不存在或已过期")
	}
	return updated.taskView(), nil
}

// saveBlueprintJob 职责：复核归属并保存已有蓝图。使用：处理初次保存或显式重试。边界：任务完成后才能保存，成功后释放大对象。
func (s *AgentService) saveBlueprintJob(ctx context.Context, input blueprint.SaveArgs) (map[string]any, error) {
	taskID := input.TaskID
	task, ok := s.tasks.get(taskID)
	if !ok || !task.visibleToContext(ctx) {
		return nil, errors.New("蓝图任务不存在或已过期")
	}
	if task.Saved && input.Name == "" && input.ParentID == "" {
		return task.taskView(), nil
	}
	if task.Status != agentConstant.TaskSucceeded && task.Status != agentConstant.TaskSaving {
		return nil, errors.New("蓝图任务尚未成功完成，无法保存")
	}
	if task.Canceled {
		return nil, errors.New("蓝图任务已取消，无法保存")
	}
	if strings.TrimSpace(task.Blueprint) == "" {
		return nil, errors.New("蓝图内容已释放或保存过，请重新生成")
	}
	name := input.Name
	if name != "" {
		name = blueprint.SanitizeName(name)
	}
	updated, err := s.saveTaskBlueprint(taskID, name, input.ParentID)
	if err != nil {
		return nil, err
	}
	return updated.taskView(), nil
}

// visibleToContext 职责：核对蓝图任务所属会话。使用：查回、取消和保存前。边界：有归属的任务仅允许原会话。
func (task blueprintTask) visibleToContext(ctx context.Context) bool {
	sessionID := agentTasks.AgentSessionIDFromContext(ctx)
	if task.OwnerSessionID == "" {
		return true
	}
	return sessionID == task.OwnerSessionID
}
