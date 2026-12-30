package agent

// 文件职责：执行后台蓝图生成和保存。使用：已登记的异步任务。边界：上下文取消后不得自动保存。

import (
	agentConstant "DysonSphereBox/agent/constant"
	agentToolkit "DysonSphereBox/agent/toolkit"
	"DysonSphereBox/agent/tools/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	factoryContract "DysonSphereBox/helper/factory/contract"
	"context"
	"errors"
	"fmt"
	"strings"
)

// runBlueprintGeneration 在后台执行蓝图生成、拼接大蓝图并可选自动保存。
// 使用：start_blueprint_generation 启动的 goroutine；边界：任务取消或淘汰后丢弃结果，不修改业务引擎状态机。
func (s *AgentService) runBlueprintGeneration(ctx context.Context, taskID string, request build.Request, saveName, parentID string) {
	stopProgress := func() {}
	defer func() {
		if recovered := recover(); recovered != nil {
			s.protocolFailBlueprintTask(taskID, fmt.Sprintf("蓝图生成异常：%v", recovered))
		}
	}()
	defer func() { stopProgress() }()
	if _, ok := s.tasks.get(taskID); !ok {
		return
	}
	if !s.tasks.update(taskID, func(task *blueprintTask) {
		task.Status = agentConstant.TaskRunning
		task.Message = "正在生成蓝图"
	}) {
		s.emitTaskUpdated(taskID)
		return
	}
	s.emitTaskUpdated(taskID)
	observer, stop := s.startBlueprintProgress(taskID)
	stopProgress = stop
	response := s.Deps.Factory.GenerateObserved(ctx, request, taskID, observer)
	stopProgress()
	if err := blueprint.StatusError(response.Status); err != nil {
		s.failBlueprintTask(taskID, err.Error())
		return
	}
	if response.Data == nil {
		s.failBlueprintTask(taskID, "蓝图生成失败：未返回生成结果")
		return
	}
	if current, ok := s.tasks.get(taskID); !ok || current.Canceled {
		return
	}
	data := response.Data
	blueprintText := data.Blueprint
	if blueprintText == "" {
		if strings.TrimSpace(data.BlueprintRef) == "" {
			s.failBlueprintTask(taskID, "蓝图生成失败：未返回蓝图内容")
			return
		}
		text, readErr := s.readGeneratedBlueprint(data.BlueprintRef)
		if readErr != nil {
			s.failBlueprintTask(taskID, readErr.Error())
			return
		}
		blueprintText = text
	}
	if len(blueprintText) > agentConstant.MaxBlueprintBytes {
		s.failBlueprintTask(taskID, "生成的蓝图文本超过 64 MiB 上限，无法保存")
		return
	}
	warnings := make([]string, 0, min(len(data.Warnings), 20))
	for _, warning := range data.Warnings {
		if len(warnings) >= 20 {
			break
		}
		warnings = append(warnings, agentToolkit.Shorten(warning, 200))
	}
	length := data.BlueprintLength
	if length <= 0 {
		length = len(blueprintText)
	}
	hasSave := strings.TrimSpace(saveName) != ""
	if !s.tasks.update(taskID, func(task *blueprintTask) {
		task.BuildingCount = data.BuildingCount
		task.Areas = data.Areas
		task.Warnings = warnings
		task.Blueprint = blueprintText
		task.BlueprintLength = length
		task.SourcePlanID = data.SourcePlanID
		if hasSave {
			task.Status = agentConstant.TaskSaving
			task.Message = "蓝图已生成，正在保存到资源库"
			task.SaveName = saveName
			task.ParentID = parentID
		} else {
			task.Status = agentConstant.TaskSucceeded
			task.Message = "蓝图生成完成，尚未保存到资源库"
		}
	}) {
		s.emitTaskUpdated(taskID)
		return
	}
	s.emitTaskUpdated(taskID)
	if hasSave && ctx.Err() == nil && s.taskSourceToolExecutable(taskID) {
		_, _ = s.saveTaskBlueprint(taskID, saveName, parentID)
	} else if hasSave {
		if _, changed := s.tasks.cancel(taskID); changed {
			s.emitTaskUpdated(taskID)
		}
	}
}

// failBlueprintTask 将任务标记为业务失败并推送事件。
// 使用：生成或读取大蓝图等业务错误；边界：任务已取消或已被淘汰时静默跳过；映射为 completed + isError。
func (s *AgentService) failBlueprintTask(taskID, message string) {
	if s.tasks.update(taskID, func(task *blueprintTask) {
		task.Status = agentConstant.TaskFailed
		task.Message = message
	}) {
		s.emitTaskUpdated(taskID)
	}
}

// protocolFailBlueprintTask 将任务标记为协议/内部异常并推送事件。
// 使用：后台生成 panic 等非业务错误；边界：以 failed 终态交给会话。
func (s *AgentService) protocolFailBlueprintTask(taskID, message string) {
	if s.tasks.update(taskID, func(task *blueprintTask) {
		task.Status = agentConstant.TaskFailed
		task.ProtocolFailed = true
		task.Message = message
	}) {
		s.emitTaskUpdated(taskID)
	}
}

// saveTaskBlueprint 调用环境服务保存任务蓝图并记录结果。
// 使用：自动保存与 save_generated_blueprint；边界：保存失败会写入任务 SaveError 并保留蓝图文本以供重试。
func (s *AgentService) saveTaskBlueprint(taskID, name, parentID string) (blueprintTask, error) {
	task, ok := s.tasks.get(taskID)
	if !ok {
		return blueprintTask{}, errors.New("蓝图任务不存在或已过期")
	}
	if task.Canceled {
		return task, errors.New("蓝图任务已取消，无法保存")
	}
	if task.Status != agentConstant.TaskSucceeded && task.Status != agentConstant.TaskSaving {
		return task, errors.New("蓝图任务尚未成功完成，无法保存")
	}
	if strings.TrimSpace(task.Blueprint) == "" {
		if task.Saved {
			return task, nil
		}
		return task, errors.New("蓝图内容已释放，请重新生成")
	}
	saveName := strings.TrimSpace(name)
	if saveName == "" {
		saveName = strings.TrimSpace(task.SaveName)
	}
	if saveName == "" {
		saveName = strings.TrimSpace(task.Name)
	}
	if saveName == "" {
		return task, errors.New("蓝图名称不能为空")
	}
	if s.Deps.Environment == nil {
		return task, errors.New("环境管理服务不可用")
	}
	result, err := s.Deps.Environment.SaveGeneratedBlueprint(strings.TrimSpace(parentID), saveName, task.Blueprint)
	if err != nil {
		saveErr := err.Error()
		if updated, recorded := s.tasks.recordSave(taskID, "", saveErr, name, parentID); recorded {
			s.emitTaskUpdated(taskID)
			return updated, errors.New("保存蓝图失败：" + saveErr)
		}
		return task, errors.New("保存蓝图失败：" + saveErr)
	}
	itemID := ""
	if result.Blueprint != nil {
		itemID = result.Blueprint.ID
	}
	updated, recorded := s.tasks.recordSave(taskID, itemID, "", name, parentID)
	if !recorded {
		return task, errors.New("记录蓝图保存状态失败，任务可能已取消")
	}
	s.emitTaskUpdated(taskID)
	return updated, nil
}

// readGeneratedBlueprint 分片读取生成器暂存的大蓝图文本。
// 使用：生成结果 Blueprint 为空且 BlueprintRef 非空时；边界：总量超过 64 MiB 立即失败，不接受路径参数。
func (s *AgentService) readGeneratedBlueprint(ref string) (string, error) {
	var builder strings.Builder
	offset := 0
	for {
		response := s.Deps.Factory.ReadBlueprintChunk(factoryContract.ChunkRequest{Token: ref, Offset: offset})
		if err := blueprint.StatusError(response.Status); err != nil {
			return "", fmt.Errorf("读取生成蓝图失败：%w", err)
		}
		if response.Data == nil {
			return "", errors.New("读取生成蓝图失败：未返回分片数据")
		}
		if builder.Len()+len(response.Data.Text) > agentConstant.MaxBlueprintBytes {
			return "", errors.New("生成的蓝图文本超过 64 MiB 上限，无法读取")
		}
		builder.WriteString(response.Data.Text)
		if response.Data.Done {
			break
		}
		if response.Data.NextOffset <= offset {
			return "", errors.New("读取生成蓝图失败：分片偏移未前进")
		}
		offset = response.Data.NextOffset
	}
	if builder.Len() == 0 {
		return "", errors.New("读取生成蓝图失败：蓝图内容为空")
	}
	return builder.String(), nil
}
