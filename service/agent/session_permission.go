package agent

// 文件职责：记录权限中止和工具审计。使用：处理模型工具请求。边界：受限工具不能通过重复调用恢复。

import (
	"DysonSphereBox/agent/audit"
	agentConstant "DysonSphereBox/agent/constant"
	boxtools "DysonSphereBox/agent/tools"
	"strings"
)

// findToolSpecIn 在给定注册表快照中按工具名查找规格。
// 使用：runLoop 构建审计上下文与依赖阻断；边界：只读查找，不修改工具注册表。
func (s *AgentService) findToolSpecIn(specs []boxtools.ToolSpec, name string) (boxtools.ToolSpec, bool) {
	for _, spec := range specs {
		if spec.Name == name {
			return spec, true
		}
	}
	return boxtools.ToolSpec{}, false
}

// buildToolAuditContext 构造工具审计上下文。
// 使用：runLoop 记录调用与结果日志；边界：隐藏或不存在工具不写入显示名与分组，避免日志泄露隐藏信息；用户 ID 仅来自后端身份。
func (s *AgentService) buildToolAuditContext(userID, sessionID, requestGroupID, name string, spec boxtools.ToolSpec, hasSpec bool, snapshot visibilitySnapshot, snapshotErr error) audit.ToolAuditContext {
	ctx := audit.ToolAuditContext{
		UserID:         userID,
		SessionID:      sessionID,
		RequestGroupID: requestGroupID,
		ToolName:       name,
	}
	if hasSpec && snapshotErr == nil && !snapshot.isHidden(spec) {
		ctx.ToolDisplayName = boxtools.DisplayName(spec)
		ctx.ToolGroup = spec.Group
		ctx.ToolGroupDisplayName = boxtools.GroupDisplayName(spec.Group)
	}
	return ctx
}

// dependentToolNames 计算直接或间接依赖指定工具的全部工具名。
// 使用：权限拒绝后中止依赖该工具的后续任务；边界：只依据生成器校验过的依赖声明，不推断隐式调用关系。
func (s *AgentService) dependentToolNames(specs []boxtools.ToolSpec, denied string) []string {
	blocked := map[string]bool{denied: true}
	var result []string
	changed := true
	for changed {
		changed = false
		for _, spec := range specs {
			if blocked[spec.Name] {
				continue
			}
			for _, dependency := range spec.Dependencies {
				if blocked[dependency] {
					blocked[spec.Name] = true
					result = append(result, spec.Name)
					changed = true
					break
				}
			}
		}
	}
	return result
}

// permissionStopReply 生成权限中止后的确定性中文回复。
// 使用：调度层阻止重复尝试后直接写入会话；边界：遵循权限不足回复规范，只报告真实已完成操作，不暴露工具参数或内部配置。
func (s *AgentService) permissionStopReply(failure structuredToolFailure, spec boxtools.ToolSpec, hasSpec, groupDisabled bool, completed []string) string {
	reasonLine := ""
	if failure.Error.Code == agentConstant.ToolErrorCodeToolUnavailable {
		if len(completed) > 0 {
			return "已完成：\n" + "- " + strings.Join(completed, "\n- ") + "\n\n未完成：\n- 所需功能当前不可用\n\n原因：\n当前无法使用所需功能，相关任务已中止。"
		}
		return "当前无法使用所需功能，相关任务已中止。"
	}
	toolName := strings.TrimSpace(failure.Error.ToolDisplayName)
	groupName := strings.TrimSpace(failure.Error.GroupDisplayName)
	if hasSpec {
		if toolName == "" {
			toolName = boxtools.DisplayName(spec)
		}
		if groupName == "" {
			groupName = boxtools.GroupDisplayName(spec.Group)
		}
	}
	if groupDisabled && groupName != "" {
		reasonLine = "当前未开启「" + groupName + "」工具组权限，无法完成该操作，相关任务已中止。"
	} else if toolName != "" {
		reasonLine = "当前未开启「" + toolName + "」权限，无法执行该操作，相关任务已中止。请开启对应权限后重试。"
	} else {
		reasonLine = "当前未获得所需工具的使用权限，相关任务已中止。请开启对应权限后重试。"
	}
	if failure.Error.Code == agentConstant.ToolErrorCodeToolUnavailable {
		reasonLine = "当前无法使用所需功能，相关任务已中止。"
	}
	if len(completed) == 0 {
		return reasonLine
	}
	uncompleted := toolName
	if uncompleted == "" {
		uncompleted = "受限操作"
	}
	return "已完成：\n- " + strings.Join(completed, "\n- ") + "\n\n未完成：\n- " + uncompleted + "\n\n原因：\n" + reasonLine
}

// abortRunForPermission 在权限不足重复尝试后写入确定性中止回复。
// 使用：runLoop 检测到受限调用重试时调用；边界：保留已产生的真实工具结果，不重试受限操作，不将权限错误标记为普通执行异常。
func (s *AgentService) abortRunForPermission(state *sessionState, groupID string, failure structuredToolFailure, spec boxtools.ToolSpec, hasSpec, groupDisabled bool, completed []string) {
	content := s.permissionStopReply(failure, spec, hasSpec, groupDisabled, completed)
	s.mu.Lock()
	if s.sessions[state.id] != state {
		state.status = agentConstant.StatusIdle
		s.unlockSessions()
		return
	}
	if _, err := s.appendMessageLocked(state, ChatMessage{
		Role:    "assistant",
		Content: content,
		Kind:    "final",
		Status:  "done",
	}); err != nil {
		s.lastError = "写入权限中止回复失败：" + err.Error()
	}
	state.permissionAborted = true
	if state.status == agentConstant.StatusThinking || state.status == agentConstant.StatusCallingTool || state.status == agentConstant.StatusAutoResuming {
		s.statusLocked(state, state.running, agentConstant.StatusIdle)
	}
	s.unlockSessions()
}
