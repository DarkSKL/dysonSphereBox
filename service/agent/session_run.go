package agent

// 文件职责：使用既有模型执行器推进工具续轮。使用：用户输入及授权任务通知。边界：每轮绑定目录版本，网络和 Handler 调用不占用会话锁。

import (
	"DysonSphereBox/agent/audit"
	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
	agentRuntime "DysonSphereBox/agent/runtime"
	agentToolkit "DysonSphereBox/agent/toolkit"
	boxtools "DysonSphereBox/agent/tools"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// runLoop 执行模型推理与工具调用循环。
// 使用：SendMessage 启动的后台 goroutine；边界：最多 MaxToolRounds 轮，取消或错误时结束；权限不足时程序化阻止重试与绕过，并保留独立已授权工具执行结果。
func (s *AgentService) runLoop(ctx context.Context, state *sessionState, model runModel) {
	defer state.runs.Done()
	defer s.finishRun(state)
	if ctx.Err() != nil {
		s.cancelRun(state)
		return
	}
	rt, err := s.ensureHarness()
	if err != nil {
		s.failRun(state, "初始化工具环境失败："+err.Error())
		return
	}
	llmCfg, release, err := s.borrowRunModel(ctx, model)
	if err != nil {
		if ctx.Err() != nil {
			s.cancelRun(state)
		} else {
			s.failRun(state, err.Error())
		}
		return
	}
	defer release()
	accountMode := model.provider == agentConstant.AccountProvider
	userID, identityValid := s.gatewayUserID()
	if !identityValid {
		userID = "invalid"
	}
	var allSpecs []boxtools.ToolSpec
	var version uint64
	permissionStopSeen := false
	blockedTools := make(map[string]bool)
	blockedGroups := make(map[string]bool)
	completedTools := make([]string, 0)
	var groupID, systemPrompt string
	var catalog toolCatalog
	var tools []llm.ToolDef
	err = agentRuntime.Run(ctx, llmCfg, agentConstant.MaxToolRounds, agentRuntime.Callbacks{
		Prepare: func(_ int) (agentRuntime.Request, error) {
			var promptErr error
			systemPrompt, promptErr = s.buildSystemPrompt(userID, state.id)
			if promptErr != nil {
				return agentRuntime.Request{}, fmt.Errorf("生成系统提示词失败：%w", promptErr)
			}
			view := rt.ViewFor(state.id)
			version = view.Version
			allSpecs = s.specsFor(view, false)
			systemPrompt += rt.BeforeTurn(ctx, harness.InvokeRequest{SessionID: state.id, UserID: userID})
			s.mu.Lock()
			if current, ok := s.sessions[state.id]; !ok || current != state {
				s.unlockSessions()
				return agentRuntime.Request{}, context.Canceled
			}
			// 任务通知只在所有工具结果回填后的安全边界合并进模型历史。
			if err := s.flushPendingTaskNoticesLocked(state); err != nil {
				s.unlockSessions()
				return agentRuntime.Request{}, fmt.Errorf("保存待处理任务通知失败：%w", err)
			}
			if state.status != agentConstant.StatusAutoResuming {
				s.statusLocked(state, state.running, agentConstant.StatusThinking)
			}
			groupID = state.activeGroupID
			messages := state.historySnapshotLocked()
			s.unlockSessions()

			history := s.historyFor(messages, systemPrompt, view, model.provider)
			catalog = toolCatalog{all: s.modelTools(view)}
			tools = catalog.visible(messages, groupID, s.runningGroups(state.id)...)
			return agentRuntime.Request{History: history, Tools: tools, Stream: s.streamObserver(state)}, nil
		},
		BeforeComplete: func(round int, request agentRuntime.Request) {
			if !accountMode {
				audit.RecordLLMRequest(state.id, groupID, round, llmCfg.Model, systemPrompt, request.History, request.Tools)
			}
		},
		Handle: func(round int, response agentRuntime.Response) (bool, error) {
			reply, apiTrace := response.Message, response.Trace
			if accountMode {
				apiTrace.Endpoint = ""
			}
			if response.Err != nil {
				audit.RecordAPIError(state.id, groupID, round, llmCfg.Model, apiTrace.Endpoint, apiTrace.HTTPStatus, apiTrace.DurationMs, response.Err.Error())
				return false, nil
			}
			if apiTrace.Phase == llm.TracePhaseResponse && apiTrace.Error == "" && apiTrace.HTTPStatus >= 200 && apiTrace.HTTPStatus < 300 {
				audit.RecordAPIResponse(state.id, groupID, round, llmCfg.Model, apiTrace.Endpoint, apiTrace.HTTPStatus, apiTrace.DurationMs)
			}
			if reasoning := reply.ReasoningText(); reasoning != "" && !accountMode {
				audit.RecordAssistantThinking(state.id, groupID, llmCfg.Model, reasoning, round)
			}
			if len(reply.ToolCalls) == 0 {
				content := strings.TrimSpace(reply.Content)
				if content == "" {
					content = "（模型没有返回文本内容）"
				}
				s.mu.Lock()
				assistantMessage, appendErr := s.appendStreamTerminalLocked(state, ChatMessage{
					Role: "assistant", Content: content, ReasoningContent: reply.ReasoningText(),
					ReasoningSignature: reply.ReasoningSignature, Kind: "final", Status: "done",
				})
				if appendErr == nil {
					s.statusLocked(state, state.running, agentConstant.StatusIdle)
				}
				s.unlockSessions()
				if appendErr != nil {
					return false, fmt.Errorf("保存 AI 回复失败：%w", appendErr)
				}
				if !accountMode {
					audit.RecordAssistantResponse(state.id, groupID, assistantMessage.ID, llmCfg.Model, content, round)
				}
				return false, nil
			}
			infos := make([]ToolCallInfo, 0, len(reply.ToolCalls))
			for _, call := range reply.ToolCalls {
				infos = append(infos, ToolCallInfo{
					ID:        call.ID,
					Name:      call.Function.Name,
					Arguments: call.Function.Arguments,
				})
			}
			s.mu.Lock()
			assistantMessage, appendErr := s.appendStreamTerminalLocked(state, ChatMessage{
				Role: "assistant", Content: reply.Content, ReasoningContent: reply.ReasoningText(),
				ReasoningSignature: reply.ReasoningSignature, ToolCalls: infos, Kind: "intermediate", Status: "running",
			})
			if appendErr == nil {
				s.statusLocked(state, state.running, agentConstant.StatusCallingTool)
			}
			s.unlockSessions()
			if appendErr != nil {
				return false, fmt.Errorf("保存 AI 工具调用请求失败：%w", appendErr)
			}
			if !accountMode {
				calls := make([]audit.ToolCallSummary, 0, len(infos))
				for _, info := range infos {
					calls = append(calls, audit.ToolCallSummary{ID: info.ID, Name: info.Name, Arguments: info.Arguments})
				}
				audit.RecordAssistantToolCalls(state.id, groupID, assistantMessage.ID, llmCfg.Model, reply.Content, round, calls)
			}

			roundHadStop := false
			repeatedAttempt := false
			var roundStop structuredToolFailure
			var roundStopSpec boxtools.ToolSpec
			roundStopHasSpec := false
			roundStopSet := false
			roundSnapshot, snapshotErr := s.loadVisibilitySnapshot()
			for callIndex, call := range reply.ToolCalls {
				if ctx.Err() != nil {
					return false, ctx.Err()
				}
				name := strings.TrimSpace(call.Function.Name)
				arguments := json.RawMessage(strings.TrimSpace(call.Function.Arguments))
				if len(arguments) == 0 {
					arguments = json.RawMessage("{}")
				}
				step := callIndex + 1
				spec, hasSpec := s.findToolSpecIn(allSpecs, name)
				auditCtx := s.buildToolAuditContext(userID, state.id, groupID, name, spec, hasSpec, roundSnapshot, snapshotErr)
				if !accountMode {
					audit.RecordToolCall(auditCtx, call.ID, string(arguments), round, step)
				}

				blocked := blockedTools[name] || (hasSpec && blockedGroups[spec.Group])
				var content string
				var isError bool
				var callErr error
				toolStartedAt := time.Now()
				if blocked {
					if hasSpec && snapshotErr == nil && !roundSnapshot.isHidden(spec) {
						content = s.permissionDeniedJSON(spec)
					} else {
						content = s.unavailableJSON()
					}
					isError = true
					repeatedAttempt = true
				} else {
					toolContext := context.WithValue(ctx, requestKey{}, harness.InvokeRequest{SessionID: state.id, GroupID: groupID, UserID: userID, CallID: call.ID, RegistryVersion: version})
					content, isError, callErr = catalog.call(toolContext, s, tools, name, arguments)
				}
				toolDurationMs := time.Since(toolStartedAt).Milliseconds()
				if callErr != nil {
					content = fmt.Sprintf(`{"error":"工具调用失败：%s"}`, callErr.Error())
					isError = true
				}
				// 查看种子数据的结果不套用 16 KiB 工具结果预算，避免截断为非法 JSON；体量由任务筛选条件和 limits 控制。
				if name != "get_seed_task" {
					content, _ = agentToolkit.TruncateBytes(content, agentConstant.MaxToolResultBytes, "\n[已截断]")
				}
				toolStatus := "done"
				taskID := ""
				var taskPayload struct {
					TaskID string `json:"taskId"`
				}
				if json.Unmarshal([]byte(content), &taskPayload) == nil {
					taskID = strings.TrimSpace(taskPayload.TaskID)
					if taskID != "" {
						toolStatus = "waiting_background"
					}
				}
				permissionResult := "allowed"
				denyReason := ""
				toolError := ""
				if callErr != nil {
					toolError = callErr.Error()
				}
				if failure, isStop := s.parsePermissionStop(content); isStop {
					permissionResult = "denied"
					denyReason = s.describeDenyReason(failure.Error.Code, spec, hasSpec, roundSnapshot, snapshotErr)
					if blocked {
						denyReason = "blocked_repeat"
					}
					if failure.Error.Code == agentConstant.ToolErrorCodeToolUnavailable {
						permissionResult = "unavailable"
					}
					if toolError == "" {
						toolError = failure.Error.Message
					}
					if permissionStopSeen || roundHadStop {
						repeatedAttempt = true
					}
					roundHadStop = true
					permissionStopSeen = true
					if !roundStopSet {
						roundStop = failure
						roundStopSpec = spec
						roundStopHasSpec = hasSpec
						roundStopSet = true
					}
					blockedTools[name] = true
					if hasSpec {
						if !s.groupPermissionEnabled(spec.Group) {
							blockedGroups[spec.Group] = true
						}
						for _, dependent := range s.dependentToolNames(allSpecs, spec.Name) {
							blockedTools[dependent] = true
						}
					}
					s.mu.Lock()
					if current, ok := s.sessions[state.id]; ok && current == state {
						state.permissionAborted = true
					}
					s.unlockSessions()
				}
				if !isError && hasSpec {
					label := boxtools.DisplayName(spec)
					if taskID != "" {
						label += "（已启动异步任务）"
					}
					completedTools = append(completedTools, label)
				}
				if !accountMode {
					audit.RecordToolResult(auditCtx, call.ID, content, taskID, toolError, isError, toolDurationMs, round, step, permissionResult, denyReason)
				}
				s.mu.Lock()
				if _, err := s.appendMessageLocked(state, ChatMessage{
					Role:       "tool",
					ToolName:   name,
					ToolCallID: call.ID,
					Content:    content,
					IsError:    isError,
					Kind:       "tool",
					TaskID:     taskID,
					Status:     toolStatus,
				}); err != nil {
					s.unlockSessions()
					return false, fmt.Errorf("保存工具结果失败：%w", err)
				}
				s.unlockSessions()
			}
			// 首次权限不足允许模型按回复规范说明并继续独立任务；若再次尝试受限调用则程序化中止整个相关流程。
			if roundHadStop && repeatedAttempt {
				groupDisabled := roundStopHasSpec && !s.groupPermissionEnabled(roundStopSpec.Group)
				s.abortRunForPermission(state, groupID, roundStop, roundStopSpec, roundStopHasSpec, groupDisabled, completedTools)
				return false, nil
			}
			return true, nil
		},
	})
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			s.cancelRun(state)
		} else {
			s.failRun(state, err.Error())
		}
	}
}
