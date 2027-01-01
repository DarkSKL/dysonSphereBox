package agent

// 文件职责：使用既有模型执行器推进工具续轮。使用：用户输入及授权任务通知。边界：每轮绑定目录版本，网络和 Handler 调用不占用会话锁。

import (
	"DysonSphereBox/agent/audit"
	agentConstant "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
	agentRuntime "DysonSphereBox/agent/runtime"
	"DysonSphereBox/agent/toolkit"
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
	var view harness.View
	results := runResults{rt: rt, owner: s, state: state, user: userID}
	var progress toolkit.Progress
	var report actionReport
	var hint string
	turn := contextTurn{owner: s, state: state, rt: rt, provider: model.provider, replay: map[string]bool{}}
	turn.scope = harness.ContextScope{SessionID: state.id, UserID: userID, Role: "fast", InstanceID: "fast"}
	var settled []harness.ContextResult
	profile := agentRuntime.ProfileFor(state.assistantType)
	err = agentRuntime.Run(ctx, llmCfg, profile.MaxToolRounds, agentRuntime.Callbacks{
		Prepare: func(round int) (agentRuntime.Request, error) {
			if e := s.refreshPolicy(rt); e != nil {
				return agentRuntime.Request{}, fmt.Errorf("刷新工具权限失败：%w", e)
			}
			var refreshed bool
			view, refreshed = rt.RefreshSessionView(state.id, view)
			if refreshed {
				version = view.Version
				catalog.all = s.modelTools(baselineView(view))
				allSpecs = s.specsFor(view, false)
			}

			var promptErr error
			systemPrompt, promptErr = s.promptFor(userID, state.id, baselineView(view))
			if promptErr != nil {
				return agentRuntime.Request{}, fmt.Errorf("生成系统提示词失败：%w", promptErr)
			}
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
			turn.scope.GroupID, turn.scope.Generation = groupID, state.generation
			messages := state.historySnapshotLocked()
			s.unlockSessions()

			if round > profile.MaxToolRounds-profile.WrapUpRounds {
				systemPrompt += fmt.Sprintf("\n当前第%d/%d轮。优先用文字交代已核实进度、待核实事项及阻塞。最后一轮调用后没有追加推理，避免开启新长任务。", round, profile.MaxToolRounds)
			}
			if hint != "" {
				systemPrompt += "\n" + hint
			}
			history, visible, prepareErr := turn.build(ctx, round, view, &catalog, messages, systemPrompt)
			if prepareErr != nil {
				return agentRuntime.Request{}, prepareErr
			}
			tools = visible
			tools = results.prepare(groupID, version, tools)
			return agentRuntime.Request{History: history, Tools: tools, Validate: turn.validate, Stream: s.streamObserver(state)}, nil
		},
		BeforeComplete: func(round int, request agentRuntime.Request) {
			turn.recordSize(request.History, request.Tools)
			if !accountMode && !turn.enhanced {
				audit.RecordLLMRequest(state.id, groupID, round, llmCfg.Model, systemPrompt, request.History, request.Tools)
			}
		},
		Handle: func(round int, response agentRuntime.Response) (bool, error) {
			reply, apiTrace := response.Message, response.Trace
			turn.recordTrace(apiTrace, response.Err)
			if response.Err != nil {
				turn.settle(ctx, round, nil, false)
			}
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
			if turn.enhanced && !turn.current() {
				return false, errors.New("授权或请求版本已变化，已舍弃本轮结果")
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
				turn.settle(ctx, round, nil, true)
				return false, nil
			}
			seenCalls := make(map[string]bool, len(reply.ToolCalls))
			infos := make([]ToolCallInfo, 0, len(reply.ToolCalls))
			for _, call := range reply.ToolCalls {
				if strings.TrimSpace(call.ID) == "" || seenCalls[call.ID] {
					return false, fmt.Errorf("模型返回空白或重复调用号，本批未执行")
				}
				seenCalls[call.ID] = true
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
					calls = append(calls, audit.ToolCallSummary{ID: info.ID, Name: info.Name, Arguments: redactedToolValue(view, info.Name, info.Arguments)})
				}
				audit.RecordAssistantToolCalls(state.id, groupID, assistantMessage.ID, llmCfg.Model, reply.Content, round, calls)
			}

			progress.BeginBatch()
			settled = settled[:0]
			roundHadStop := false
			repeatedAttempt := false
			var roundStop structuredToolFailure
			var roundStopSpec boxtools.ToolSpec
			roundStopHasSpec := false
			roundStopSet := false
			roundSnapshot, snapshotErr := s.loadVisibilitySnapshot()
			for callIndex, call := range reply.ToolCalls {
				if turn.enhanced && !turn.current() {
					return false, errors.New("会话代次、现场或配置已改变，未提交剩余调用")
				}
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
					audit.RecordToolCall(auditCtx, call.ID, redactedToolValue(view, name, string(arguments)), round, step)
				}

				blocked := blockedTools[name] || (hasSpec && blockedGroups[spec.Group])
				var content string
				var isError bool
				var callErr error
				toolStartedAt := time.Now()
				outcome := toolOutcome{}
				toolContext := outcome.resultContext(ctx, view, name)
				key := toolkit.RequestDigest(name, arguments)
				previous := progress.Duplicate(outcome.cap, key)
				if blocked {
					if hasSpec && snapshotErr == nil && !roundSnapshot.isHidden(spec) {
						content = s.permissionDeniedJSON(spec)
					} else {
						content = s.unavailableJSON()
					}
					isError = true
					repeatedAttempt = true
				} else {
					toolContext = context.WithValue(toolContext, requestKey{}, turn.boundInvocation(round, call.ID))
					if name == resultReader {
						content, isError, callErr = results.read(toolContext, arguments, tools)
					} else if previous.ID != "" {
						if denial := s.checkUnloadedTool(toolContext, name, arguments); denial != nil {
							content, isError = toolkit.ResultJSON(denial), true
						} else if outcome.cap.Kind == harness.GameAction {
							content = toolkit.ResultJSON(map[string]string{"status": previous.Status, "operationId": previous.Operation, "sourceCallId": previous.ID, "notice": "原动作尚待核实，本次未提交。按原号查回，禁止重放。"})
							outcome.status = previous.Status
						} else {
							content = toolkit.ResultJSON(map[string]string{"sourceCallId": previous.ID, "notice": "本批已读取，复用该回执。"})
						}
					} else {
						content, isError, callErr = catalog.call(toolContext, s, tools, name, arguments)
						if name == "load_tools" && !isError && callErr == nil {
							var selection groupSelection
							if json.Unmarshal([]byte(content), &selection) == nil {
								catalog.selected = selection.Groups
								catalog.singles = selection.Tools
							}
						}

					}
				}
				toolDurationMs := time.Since(toolStartedAt).Milliseconds()
				var failure structuredToolFailure
				isStop := false
				if isError && !outcome.invoked {
					failure, isStop = s.parsePermissionStop(content)
				}
				content, isError = outcome.finish(s, state.id, name, content, isError, isStop, callErr)
				toolStatus, taskID := outcome.status, outcome.taskID
				if turn.enhanced {
					settled = append(settled, turn.observedResult(outcome, call.ID, toolStatus, isError, previous.ID != "", arguments))
				}
				if (previous.ID == "" || isError) && !isStop {
					report.observe(outcome, isError)
					progress.Observe(outcome.cap, key, call.ID, toolStatus, outcome.receiptStatus, content, isError)
				}
				originalResult := content
				content = results.bound(content, name, call.ID, toolStatus, isError, tools, outcome.game())
				permissionResult := "allowed"
				denyReason := ""
				toolError := outcome.diagnostic
				if isStop {
					permissionResult = "denied"
					denyReason = s.describeDenyReason(failure.Error.Code, spec, hasSpec, roundSnapshot, snapshotErr)
					if blocked {
						denyReason = "blocked_repeat"
					}
					if failure.Error.Code == agentConstant.ToolErrorCodeToolUnavailable {
						permissionResult = "unavailable"
					}
					toolError = failure.Error.Message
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
				if previous.ID == "" && !isError && hasSpec && (toolStatus == "done" || taskID != "") {
					label := boxtools.DisplayName(spec)
					if taskID != "" {
						label += "（已启动异步任务）"
					}
					completedTools = append(completedTools, label)
				}
				if !accountMode {
					audit.RecordToolResult(auditCtx, call.ID, redactedToolValue(view, name, content), taskID, toolError, isError, toolDurationMs, round, step, permissionResult, denyReason)
				}
				s.mu.Lock()
				savedResult, saveErr := s.appendMessageLocked(state, ChatMessage{
					Role:       "tool",
					ToolName:   name,
					ToolCallID: call.ID,
					Content:    content,
					IsError:    isError,
					Kind:       "tool",
					TaskID:     taskID,
					Status:     toolStatus,
				})
				if saveErr != nil {
					s.unlockSessions()
					return false, fmt.Errorf("保存工具结果失败：%w", saveErr)
				}
				s.unlockSessions()
				if turn.enhanced && len(reply.ToolCalls) == 1 && !isError && previous.ID == "" && originalResult == content {
					turn.recordQuery(round, assistantMessage, savedResult, outcome)
				}
				if turn.enhanced && outcome.cap.Kind == harness.ContextMemory {
					turn.replay[savedResult.ID] = true
				}
			}
			turn.settle(ctx, round, settled, false)
			// 首次权限不足允许模型按回复规范说明并继续独立任务；若再次尝试受限调用则程序化中止整个相关流程。
			if roundHadStop && repeatedAttempt {
				groupDisabled := roundStopHasSpec && !s.groupPermissionEnabled(roundStopSpec.Group)
				s.abortRunForPermission(state, groupID, roundStop, roundStopSpec, roundStopHasSpec, groupDisabled, completedTools)
				return false, nil
			}
			var stalled bool
			hint, stalled = progress.EndBatch()
			if stalled && round < profile.MaxToolRounds {
				return false, s.completeBoundedRun(state, report.summary(hint))
			}
			return true, nil
		},
	})
	if err != nil {
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			s.cancelRun(state)
		} else if errors.Is(err, agentRuntime.ErrToolRoundLimit) {
			message := report.summary(fmt.Sprintf("已达到本次工具轮数上限（%d 轮），已停止。", profile.MaxToolRounds))
			if saveErr := s.completeBoundedRun(state, message); saveErr != nil {
				s.failRun(state, saveErr.Error())
			}
		} else {
			s.failRun(state, err.Error())
		}
	}
}

// completeBoundedRun 只落本地收尾，不再发模型请求。写入异常继续走原始失败通路。
func (s *AgentService) completeBoundedRun(state *sessionState, content string) error {
	s.mu.Lock()
	defer s.unlockSessions()
	if s.sessions[state.id] != state {
		return context.Canceled
	}
	_, err := s.appendMessageLocked(state, ChatMessage{Role: "assistant", Kind: "final", Content: content, Status: "done"})
	if err == nil {
		s.statusLocked(state, state.running, agentConstant.StatusIdle)
	}
	return err
}
