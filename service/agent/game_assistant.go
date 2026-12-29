package agent

// 文件职责：提供游戏助手独立规划对话的 Wails 入口与运行生命周期。
// 使用：主控的游戏助手页面提交目标、读取快照、停止本次规划及创建新目标。
// 边界：规划角色通过任务注册器获得独立会话，当前支持文本规划与受控的只读工具委派。

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/agent/audit"
	"DysonSphereBox/helper/agent/llm"
	agentRegistry "DysonSphereBox/helper/agent/registry"
	agentRuntime "DysonSphereBox/helper/agent/runtime"
	"DysonSphereBox/helper/agent/store"
	"DysonSphereBox/helper/gamebridge"
	"DysonSphereBox/helper/system/account"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// GameAssistantSnapshot 职责：描述当前游戏助手规划会话；使用：前端仓库回读状态和消息；边界：会话为进程内原型，模型信息不含密钥。
type GameAssistantSnapshot struct {
	// ID 职责：会话标识；使用：关联规划日志；边界：首次提交目标时创建。
	ID string `json:"id"`
	// Running 职责：是否正在规划；使用：控制发送与停止；边界：取消请求后等待退出期间仍为 true。
	Running bool `json:"running"`
	// Status 职责：当前规划状态；使用：页面展示；边界：状态不代表真实游戏任务进度。
	Status string `json:"status"`
	// Messages 职责：规划对话消息；使用：页面渲染；边界：不进入工具助手聊天历史。
	Messages []ChatMessage `json:"messages"`
	// Configured 职责：共享模型是否配置；使用：提示玩家配置模型；边界：不代表网络连接已验证。
	Configured bool `json:"configured"`
	// Model 职责：当前共享模型名；使用：页面展示；边界：模型配置改动在下一次运行生效。
	Model string `json:"model"`
	// Goal 职责：长期目标视图；使用：当前目标与阶段计划；边界：不同于工具助手聊天。
	Goal GameGoalView `json:"goal"`
	// World 职责：世界观测视图；使用：连接及进档核对；边界：过期观测不代表实时事实。
	World GameWorldView `json:"world"`
	// PersistenceError 职责：目标持久化错误；使用：页面反馈；边界：不泄露模型连接凭据。
	PersistenceError string `json:"persistenceError"`
	// Control 职责：显示写入控制权和持久化动作；使用：玩家确认与查回；边界：不授权模型自行提交。
	Control GameControlView `json:"control"`
}

// GameAssistantService 职责：管理游戏助手自身的规划会话和取消上下文；使用：Agent 服务组与前端独立入口；边界：不占用 AgentService.runningID，不注册 MCP 权限身份。
type GameAssistantService struct {
	// shared 职责：引用工具助手共享模型基础设施；使用：运行时借用模型；边界：注册后保持同一实例。
	shared *AgentService
	// registry 职责：管理角色实例与任务会话；使用：每轮规划注册及结算；边界：不向前端开放注册权限。
	registry agentRegistry.Registry
	// owner 与 lastTask 职责：保存当前目标归属和最近任务；使用：同链增量注册；边界：新目标时重置。
	owner, lastTask string
	// goal 职责：保存当前长期目标及最后核对的世界；使用：规划与持久化；边界：由 mu 保护。
	goal             GameGoalView
	lastWorld        *gamebridge.WorldObservation
	createdAt        int64
	loaded           bool
	persistenceError string
	// world 职责：保存当前进程最近读取的世界；使用：只读刷新；边界：与历史目标绑定分开管理。
	world                   gamebridge.WorldObservation
	worldStatus, worldError string
	refreshing              bool
	worldCancel             context.CancelFunc
	// observeWorld 职责：测试注入只读观测函数；使用：服务测试；边界：生产使用 gamebridge.ObserveWorld。
	observeWorld func(context.Context) (gamebridge.WorldObservation, error)
	// mu 职责：保护规划生命周期与消息；使用：所有快照和状态修改；边界：模型请求、日志和事件发送在锁外完成。
	mu sync.Mutex
	// id 职责：独立会话标识；使用：关联消息与审计；边界：新目标后重新生成。
	id string
	// status 职责：模型规划状态；使用：页面快照；边界：不表示真实游戏任务进度。
	status string
	// messages 职责：原型规划历史；使用：模型输入与页面回显；边界：只保存进程内的用户和助手文本。
	messages []ChatMessage
	// cancel 职责：当前运行取消函数；使用：停止和退出；边界：空闲时为 nil。
	cancel context.CancelFunc
	// done 职责：标记独立运行占用并通知退出；使用：单飞检查与应用关闭；边界：由当前运行唯一关闭。
	done chan struct{}
	// closed 职责：标记服务关闭；使用：拒绝退出后的发送和重置；边界：只在应用关闭时置为 true。
	closed                      bool
	controlID                   string
	actionCancel                context.CancelFunc
	actionDone                  chan struct{}
	threat                      gamebridge.ThreatTracker
	controlMode, controlMessage string
	monitorCancel               context.CancelFunc
	defenseCheckStarted         bool
}

// GetSnapshot 职责：返回游戏助手快照；使用：独立页面首次进入与更新事件；边界：复制消息，注册和读取不会启动模型或游戏桥。
func (g *GameAssistantService) GetSnapshot() GameAssistantSnapshot {
	result := GameAssistantSnapshot{Status: agentConstant.StatusIdle, Messages: []ChatMessage{}}
	if g.shared != nil {
		g.shared.configMu.Lock()
		cfg := g.shared.llmConfig()
		g.shared.configMu.Unlock()
		result.Configured = strings.TrimSpace(cfg.BaseURL) != "" && strings.TrimSpace(cfg.Model) != ""
		result.Model = cfg.Model
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	owner, valid := gameOwnerIdentity()
	if !valid {
		return result
	}
	if err := g.ensureGoalLoadedLocked(owner); err != nil {
		result.PersistenceError = err.Error()
		return result
	}
	result.Goal = g.goal
	result.Goal.Stages = slices.Clone(g.goal.Stages)
	result.World = g.worldViewLocked()
	result.Control = g.controlViewLocked()
	result.PersistenceError = g.persistenceError
	result.ID = g.id
	result.Running = g.done != nil
	if g.status != "" {
		result.Status = g.status
	}
	result.Messages = append(result.Messages, g.messages...)
	return result
}

// SendMessage 职责：追加玩家需求并异步执行独立规划；使用：游戏助手输入区；边界：每个游戏助手会话最多一个运行，模型未配置或账号未登录时拒绝发送。
func (g *GameAssistantService) SendMessage(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("消息内容不能为空")
	}
	if len([]rune(text)) > 4000 {
		return errors.New("消息内容过长，请控制在 4000 字以内")
	}
	if g.shared == nil {
		return errors.New("游戏助手尚未初始化")
	}
	if g.shared.activeProvider() == agentConstant.AccountProvider && !account.SessionState().Authenticated {
		return errors.New("请先登录 DysonSphereBox 账号")
	}
	if !g.shared.configured() {
		return errors.New("请先在工具助手中配置模型连接")
	}

	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return errors.New("游戏助手正在关闭")
	}
	if g.done != nil || g.refreshing || g.actionDone != nil {
		g.mu.Unlock()
		return errors.New("当前规划正在运行，请等待完成或先停止")
	}
	owner, valid := gameOwnerIdentity()
	if !valid {
		g.mu.Unlock()
		return errors.New("无法确认游戏助手身份")
	}
	if err := g.ensureGoalLoadedLocked(owner); err != nil {
		g.mu.Unlock()
		return err
	}
	id := g.id
	if id == "" {
		id = g.shared.nextID("game_assistant")
	}
	worldKey := "planning"
	if g.goal.BoundSessionID != "" {
		worldKey = "session:" + g.goal.BoundSessionID
	}
	groupID := g.shared.nextID("game_group")
	lease, err := g.registerTask(agentRegistry.Request{
		Owner: owner, World: worldKey, Role: "planner", Chain: id, TaskID: groupID,
		PreviousTaskID: g.lastTask, Incremental: g.lastTask != "", Brief: text, WorldSnapshot: g.planningContextLocked(),
		Signature: agentRegistry.Signature{Action: "plan"}, ExpiresAt: time.Now().Add(30 * time.Minute),
	})
	if err != nil {
		g.mu.Unlock()
		return err
	}
	previousID, previousTask, previousStatus, previousGoal, previousCreatedAt := g.id, g.lastTask, g.status, g.goal, g.createdAt
	previousMessages := slices.Clone(g.messages)
	g.id, g.owner, g.lastTask = id, owner, groupID
	if g.goal.ID == "" {
		g.goal = GameGoalView{ID: id, Objective: text, Stages: []GoalStage{}}
	}
	message := ChatMessage{ID: g.shared.nextID("game_message"), Role: "user", Kind: "user", GroupID: groupID, Content: text, Status: "done", CreatedAt: time.Now().UnixMilli()}
	g.appendLocked(message)

	g.status = agentConstant.StatusThinking
	if err := g.persistGoalLocked(); err != nil {
		g.id, g.lastTask, g.status, g.goal, g.createdAt = previousID, previousTask, previousStatus, previousGoal, previousCreatedAt
		g.messages = previousMessages
		_ = g.registry.Complete(lease, agentRegistry.Result{Status: "error"})
		g.mu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.cancel = cancel
	g.done = make(chan struct{})
	g.mu.Unlock()
	g.emitUpdated()
	go g.run(ctx, id, groupID, message, lease)
	return nil
}

// Stop 职责：请求停止本次模型规划；使用：前端停止按钮；边界：幂等且仅取消游戏助手运行，保留历史与结果。
func (g *GameAssistantService) Stop() {
	g.mu.Lock()
	g.controlID = ""
	if g.monitorCancel != nil {
		g.monitorCancel()
		g.monitorCancel = nil
	}
	g.controlMode, g.controlMessage = "paused", "玩家已停止自动控制"
	if g.actionCancel != nil {
		g.actionCancel()
	}
	if g.cancel != nil {
		g.cancel()
	}
	g.mu.Unlock()
	g.emitUpdated()
}

// ResetConversation 职责：清空当前原型规划并开启新目标；使用：前端新目标操作；边界：运行未退出时拒绝，历史不从工具助手删除。
func (g *GameAssistantService) ResetConversation() error {
	g.mu.Lock()
	if g.closed || g.done != nil || g.refreshing || g.actionDone != nil {
		g.mu.Unlock()
		return errors.New("请等待当前规划停止后再创建新目标")
	}
	owner, valid := gameOwnerIdentity()
	if !valid {
		g.mu.Unlock()
		return errors.New("无法确认游戏助手身份")
	}
	if err := g.ensureGoalLoadedLocked(owner); err != nil {
		g.mu.Unlock()
		return err
	}
	if g.persistenceError != "" {
		if err := g.persistGoalLocked(); err != nil {
			g.mu.Unlock()
			return err
		}
	}
	if err := store.ArchiveGameGoal(owner, g.id); err != nil {
		g.mu.Unlock()
		return err
	}
	g.registry.ForgetChain(g.owner, g.id)
	g.id, g.lastTask = "", ""
	g.controlID = ""
	if g.monitorCancel != nil {
		g.monitorCancel()
		g.monitorCancel = nil
	}
	g.controlMode, g.controlMessage = "paused", "已切换目标"
	g.goal, g.lastWorld, g.createdAt = GameGoalView{}, nil, 0
	g.persistenceError = ""
	g.messages = nil
	g.status = agentConstant.StatusIdle
	g.mu.Unlock()
	g.emitUpdated()
	return nil
}

// appendLocked 职责：追加并裁剪原型会话消息；使用：持有 g.mu 时调用；边界：仅内存保存，沿用既有消息条数上限。
func (g *GameAssistantService) appendLocked(message ChatMessage) {
	g.messages = append(g.messages, message)
	if len(g.messages) > agentConstant.DefaultMaxMessages {
		g.messages = g.messages[len(g.messages)-agentConstant.DefaultMaxMessages:]
	}
}

// run 职责：使用共享模型执行器完成本次规划并回填所属对话；使用：SendMessage 的独立 goroutine；边界：通过内部委派工具完成受控查询，再依据实际回执继续模型轮次。
func (g *GameAssistantService) run(ctx context.Context, id, groupID string, user ChatMessage, lease agentRegistry.Lease) {
	defer g.finishRun()
	audit.RecordTaskRegistration(id, groupID, lease)
	audit.RecordUserInput(id, groupID, user.ID, user.Content)
	cfg, release, err := g.shared.acquireRunModel(ctx)
	content := ""
	g.mu.Lock()
	owner := g.owner
	g.mu.Unlock()
	history := slices.Clone(lease.History)
	delegations := 0
	if err == nil {
		defer release()
		err = agentRuntime.Run(ctx, cfg, lease.MaxRounds, agentRuntime.Callbacks{
			Prepare: func(int) (agentRuntime.Request, error) {
				current, valid := gameOwnerIdentity()
				if !valid || current != owner {
					return agentRuntime.Request{}, errors.New("游戏助手身份已变化")
				}
				return agentRuntime.Request{History: history, Tools: g.planningTools()}, nil
			},
			BeforeComplete: func(round int, request agentRuntime.Request) {
				audit.RecordLLMRequest(id, groupID, round, cfg.Model, lease.History[0].Content, request.History, request.Tools)
			},
			Handle: func(round int, response agentRuntime.Response) (bool, error) {
				trace := response.Trace
				if response.Err != nil {
					audit.RecordAPIError(id, groupID, round, cfg.Model, trace.Endpoint, trace.HTTPStatus, trace.DurationMs, response.Err.Error())
					return false, response.Err
				}
				if trace.Phase == llm.TracePhaseResponse && trace.HTTPStatus >= 200 && trace.HTTPStatus < 300 {
					audit.RecordAPIResponse(id, groupID, round, cfg.Model, trace.Endpoint, trace.HTTPStatus, trace.DurationMs)
				}
				if reasoning := response.Message.ReasoningText(); reasoning != "" {
					audit.RecordAssistantThinking(id, groupID, cfg.Model, reasoning, round)
				}
				if len(response.Message.ToolCalls) > 0 {
					history = append(history, response.Message)
					for _, call := range response.Message.ToolCalls {
						if ctx.Err() != nil {
							return false, ctx.Err()
						}
						var payload string
						var delegateErr error
						switch call.Function.Name {
						case planToolName:
							payload, delegateErr = g.applyGoalPlan(id, groupID, json.RawMessage(call.Function.Arguments))
						case worldToolName:
							payload, delegateErr = g.observeForPlanning(ctx)
						case specialistToolName:
							if delegations >= 3 {
								return false, errors.New("本轮专业任务委派次数已达上限")
							}
							delegations++
							payload, delegateErr = g.executeSpecialist(ctx, owner, id, groupID, call)
						case delegateToolName:
							if delegations >= 3 {
								return false, errors.New("本轮工具委派次数已达上限")
							}
							delegations++
							payload, delegateErr = g.executeDelegation(ctx, owner, id, groupID, call)
						default:
							delegateErr = errors.New("当前模型工具不可用")
						}
						if delegateErr != nil {
							if ctx.Err() != nil {
								return false, ctx.Err()
							}
							data, _ := json.Marshal(map[string]string{"status": "error", "error": delegateErr.Error()})
							payload = string(data)
						}
						history = append(history, llm.Message{Role: "tool", Name: call.Function.Name, ToolCallID: call.ID, Content: payload})
					}
					return true, nil
				}
				content = strings.TrimSpace(response.Message.Content)
				if content == "" {
					return false, errors.New("模型没有返回规划内容")
				}
				return false, nil
			},
		})
	}
	g.mu.Lock()
	message := ChatMessage{ID: g.shared.nextID("game_message"), Role: "assistant", Kind: "final", GroupID: groupID, CreatedAt: time.Now().UnixMilli()}
	switch {
	case ctx.Err() != nil:
		message.Content, message.Status = "已停止本次规划。", "canceled"
		g.status = agentConstant.StatusIdle
	case err != nil:
		message.Content, message.Status, message.IsError = "规划失败："+err.Error(), "error", true
		g.status = agentConstant.StatusError
	default:
		message.Content, message.Status = content, "done"
		g.status = agentConstant.StatusIdle
	}
	result := agentRegistry.Result{Status: message.Status}
	if message.Status == "done" {
		result.Output = message.Content
	}
	if registryErr := g.registry.Complete(lease, result); registryErr != nil {
		message.Content, message.Status, message.IsError = "任务会话结算失败："+registryErr.Error(), "error", true
		g.status = agentConstant.StatusError
	}
	g.appendLocked(message)
	_ = g.persistGoalLocked()
	g.mu.Unlock()
	switch message.Status {
	case "canceled":
		audit.RecordCanceled(id, groupID)
	case "error":
		audit.RecordRunFailed(id, groupID, message.Content)
	default:
		audit.RecordAssistantResponse(id, groupID, message.ID, cfg.Model, content, 1)
	}
}

// finishRun 职责：释放独立运行槽位并通知前端；使用：运行 goroutine 退出时调用；边界：同一服务只允许一个活动运行，后续提交不会复用旧取消上下文。
func (g *GameAssistantService) finishRun() {
	g.mu.Lock()
	g.cancel()
	g.cancel = nil
	close(g.done)
	g.done = nil
	g.mu.Unlock()
	g.emitUpdated()
}

// emitUpdated 职责：通知游戏助手快照发生变化；使用：提交及规划退出后；边界：仅发送失效信号，不复用工具助手会话事件。
func (g *GameAssistantService) emitUpdated() {
	if core.GLOBAL.RuntimeContext != nil {
		runtime.EventsEmit(core.GLOBAL.RuntimeContext, agentConstant.EventGameAssistantUpdated)
	}
}

// shutdown 职责：停止游戏助手并关闭后续提交；使用：服务组退出时先于共享 AgentService；边界：等待当前运行退出，超时后继续释放共享基础设施。
func (g *GameAssistantService) shutdown() {
	g.mu.Lock()
	g.closed = true
	g.controlID = ""
	if g.monitorCancel != nil {
		g.monitorCancel()
		g.monitorCancel = nil
	}
	if g.actionCancel != nil {
		g.actionCancel()
	}
	if g.worldCancel != nil {
		g.worldCancel()
	}
	if g.cancel != nil {
		g.cancel()
	}
	done := g.done
	actionDone := g.actionDone
	g.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	if actionDone != nil {
		select {
		case <-actionDone:
		case <-time.After(2 * time.Second):
		}
	}
}
