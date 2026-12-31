package agent

// 文件职责：将可信会话身份和宿主限制接入内存调用管道。
// 使用：模型工具执行和未加载项预检。边界：授权由同一内核完成，业务参数不能覆盖身份或开关。

import (
	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/tasks"
	boxtools "DysonSphereBox/agent/tools"
	systemAPI "DysonSphereBox/apiDefinition/system"
	helperAccount "DysonSphereBox/helper/system/account"
	"context"
	"encoding/json"
	"strings"
)

// structuredToolFailure 职责：复用内核拒绝结构；使用：模型续轮识别；边界：真实业务错误另行处理。
type structuredToolFailure = harness.Failure

// requestKey 职责：保存单次模型真实身份；使用：会话循环向调用层传递；边界：仅在后端构造。
type requestKey struct{}

// permissionDeniedJSON 职责：构造重复受限调用结果；使用：会话中止；边界：只用于可见能力。
func (s *AgentService) permissionDeniedJSON(spec boxtools.ToolSpec) string {
	raw, _ := json.Marshal(harness.Denied(agentConstant.ToolErrorCodePermissionDenied, harness.Capability{DisplayName: boxtools.DisplayName(spec), GroupName: boxtools.GroupDisplayName(spec.Group)}))
	return string(raw)
}

// unavailableJSON 职责：构造不泄露元数据的错误；使用：不可用能力；边界：隐藏与未知一致。
func (s *AgentService) unavailableJSON() string {
	raw, _ := json.Marshal(harness.Denied(agentConstant.ToolErrorCodeToolUnavailable, harness.Capability{}))
	return string(raw)
}

// parsePermissionStop 解析工具结果是否为权限/不可用强制中止。
// 使用：会话工具循环与任务终止判断；边界：普通工具业务错误不会触发权限中止逻辑。
func (s *AgentService) parsePermissionStop(content string) (structuredToolFailure, bool) {
	var payload structuredToolFailure
	if err := json.Unmarshal([]byte(content), &payload); err != nil {
		return structuredToolFailure{}, false
	}
	if payload.Success || payload.Error.Action != agentConstant.ToolErrorActionStop {
		return structuredToolFailure{}, false
	}
	switch payload.Error.Code {
	case agentConstant.ToolErrorCodePermissionDenied, agentConstant.ToolErrorCodeToolUnavailable:
		return payload, true
	default:
		return structuredToolFailure{}, false
	}
}

// gatewayUserID 职责：读取后端确认的身份；使用：调用、审批及台账隔离；边界：账号隔离同时绑定服务器和用户，未验证身份拒绝。
func (s *AgentService) gatewayUserID() (string, bool) {
	return verifiedGatewayUser(helperAccount.SessionState())
}

// verifiedGatewayUser 职责：统一业务主体构造；使用：工具校验与设置视图；边界：未核验保留拒绝语义。
func verifiedGatewayUser(state systemAPI.AccountSessionState) (string, bool) {
	if !state.Authenticated {
		return "local", true
	}
	if !state.Verified || strings.TrimSpace(state.ServerKey) == "" || strings.TrimSpace(state.SubjectID) == "" {
		return "", false
	}
	identity, _ := json.Marshal([]string{state.ServerKey, state.SubjectID})
	return "account:" + string(identity), true
}

// gatewaySessionValid 校验当前工具调用所属聊天会话仍然有效。
// 使用：网关执行前校验；边界：内部获取会话锁，要求会话已加载；缺失、删除或未加载均拒绝。
func (s *AgentService) gatewaySessionValid(sessionID string) bool {
	trimmed := strings.TrimSpace(sessionID)
	if trimmed == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.sessionsLoaded {
		return false
	}
	_, ok := s.sessions[trimmed]
	return ok
}

// beforeInvoke 职责：再次核实真实用户和会话；使用：包括审批在内的所有插件调用；边界：只能拒绝，无法更改四档策略。
func (s *AgentService) beforeInvoke(_ context.Context, q harness.InvokeRequest, cap *harness.Capability) *harness.Failure {
	if cap != nil && cap.Kind == harness.ContextMemory && (!s.validContextScope(q.Scope) || s.contextRevision(q.SessionID, q.RegistryVersion) != q.Revision) {
		return harness.Denied(agentConstant.ToolErrorCodePermissionDenied, harness.Capability{})
	}
	user, ok := s.gatewayUserID()
	if !ok || user != q.UserID || !s.gatewaySessionValid(q.SessionID) {
		return harness.Denied(agentConstant.ToolErrorCodePermissionDenied, harness.Capability{})
	}
	return nil
}

// invocation 职责：将会话当前轮标识交给内核；使用：业务工具和预检共用；边界：不从模型 JSON 读取授权。
func (s *AgentService) invocation(ctx context.Context, name string, args json.RawMessage) harness.InvokeRequest {
	req, ok := ctx.Value(requestKey{}).(harness.InvokeRequest)
	if !ok {
		req.UserID, _ = s.gatewayUserID()
		req.SessionID = tasks.AgentSessionIDFromContext(ctx)
		req.GroupID = tasks.AgentGroupIDFromContext(ctx)
	}
	req.CapabilityName, req.Arguments = strings.TrimSpace(name), args
	return req
}

// checkUnloadedTool 职责：分类未加载调用。使用：按当前身份预检并返回拒绝详情。边界：只区分通过或拒绝，不执行工具，实际审计由会话循环记录。
func (s *AgentService) checkUnloadedTool(ctx context.Context, name string, args json.RawMessage) *harness.Failure {
	rt, err := s.ensureHarness()
	if err != nil || s.refreshPolicy(rt) != nil {
		return harness.Denied(agentConstant.ToolErrorCodePermissionDenied, harness.Capability{})
	}
	return rt.Check(ctx, s.invocation(ctx, name, args))
}

// invokeTool 职责：执行进程内工具，仅在模型边界编码最终值；使用：会话续轮；边界：失败返回结构化结果，任务保留原句柄。
func (s *AgentService) invokeTool(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	rt, err := s.ensureHarness()
	if err == nil {
		err = s.refreshPolicy(rt)
	}
	if err != nil {
		return s.unavailableJSON(), true, nil
	}
	out := rt.Invoke(ctx, s.invocation(ctx, name, args))
	if receipt, ok := ctx.Value(outcomeKey{}).(*toolOutcome); ok {
		out = receipt.capture(out)
	}
	return s.modelResult(out)
}

// modelResult 职责：把终态错误、任务句柄或业务值转换成模型文本；使用：结束一次函数调用；边界：无需中间协议和反序列化。
func (*AgentService) modelResult(out harness.InvokeResult) (string, bool, error) {
	value := out.Value
	switch {
	case out.Failure != nil:
		value = out.Failure
	case out.Err != nil:
		value = map[string]string{"error": out.Err.Error()}
	default:
		switch task := value.(type) {
		case tasks.TaskResult:
			return task.Task.HandleJSON(), false, nil
		case *tasks.TaskResult:
			if task != nil {
				return task.Task.HandleJSON(), false, nil
			}
		}
	}
	body, err := json.Marshal(value)
	return string(body), out.Failure != nil || out.Err != nil || err != nil, err
}

// describeDenyReason 职责：归类内部拒绝原因；使用：审计；边界：不泄露隐藏配置。
func (s *AgentService) describeDenyReason(code string, spec boxtools.ToolSpec, found bool, snapshot visibilitySnapshot, err error) string {
	if err != nil {
		return "visibility_config_error"
	}
	if !found {
		return "tool_unavailable"
	}
	if reason := snapshot.hiddenReason(spec); reason != "" {
		return reason
	}
	if code == agentConstant.ToolErrorCodeToolUnavailable {
		return "tool_unavailable"
	}
	if !s.groupPermissionEnabled(spec.Group) {
		return "group_permission_denied"
	}
	return "tool_permission_denied"
}
