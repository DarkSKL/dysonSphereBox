package agent

// 文件职责：管理玩家确认、动作资源锁、控制权及持久化回执恢复。
// 使用：游戏助手前端与专业角色预演回调；边界：模型不能执行真实动作，未知结果不自动重发。

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"DysonSphereBox/helper/agent/llm"
	"DysonSphereBox/helper/agent/store"
	"DysonSphereBox/helper/gamebridge"
	agentModel "DysonSphereBox/model/agent"
	"github.com/google/uuid"
)

// GameActionView 职责：向玩家展示确切参数及操作回执；使用：审批和恢复面板；边界：不暴露内部控制凭据。
type GameActionView struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	SessionID  string `json:"sessionId"`
	Status     string `json:"status"`
	Args       string `json:"args"`
	Preview    string `json:"preview"`
	Receipt    string `json:"receipt"`
	Message    string `json:"message"`
	CanApprove bool   `json:"canApprove"`
	CanRecover bool   `json:"canRecover"`
	CanReview  bool   `json:"canReview"`
}

// GameControlView 职责：展示控制模式与动作台账；使用：游戏助手快照；边界：停发状态不代表插件中已提交的动作已中断。
type GameControlView struct {
	Mode       string           `json:"mode"`
	Message    string           `json:"message"`
	Busy       bool             `json:"busy"`
	Monitoring bool             `json:"monitoring"`
	Actions    []GameActionView `json:"actions"`
}

// gameActionAllowed 职责：复核已有 MCP 工具权限；使用：玩家审批和查回；边界：不将页面确认视为工具权限开关。
func (g *GameAssistantService) gameActionAllowed(name string) bool {
	if g.shared == nil {
		return false
	}
	spec, ok := g.shared.findToolSpec(name)
	snapshot, err := g.shared.loadVisibilitySnapshot()
	return ok && err == nil && g.shared.isToolAvailable(spec, snapshot)
}

// controlViewLocked 职责：读取当前目标动作及未决事项；使用：持锁生成快照；边界：控制编号和批准有效期由后端判断。
func (g *GameAssistantService) controlViewLocked() GameControlView {
	view := GameControlView{Mode: g.controlMode, Message: g.controlMessage, Busy: g.actionDone != nil, Monitoring: g.monitorCancel != nil, Actions: []GameActionView{}}
	if view.Mode == "" {
		view.Mode = "paused"
	}
	actions, err := store.ListGameActions(g.owner, g.id)
	if err != nil {
		view.Message = err.Error()
		return view
	}
	ready := g.worldViewLocked().Status == "ready"
	writeAllowed := g.gameActionAllowed("execute_game_action")
	pending, pendingErr := store.HasUnresolvedGameAction(g.world.SessionID)
	if pendingErr != nil {
		view.Message = pendingErr.Error()
	}
	for _, a := range actions {
		status := a.Status
		canRecover := slices.Contains([]string{"submitting", "pending", "unverified", "unknown", "partial"}, status)
		current := a.ControlID == g.controlID && g.controlID != "" && a.GoalID == g.id && a.PlanVersion == g.goal.PlanVersion && a.SessionID == g.goal.BoundSessionID && a.ExpiresAt > time.Now().UnixMilli()
		if status == "proposed" && !current {
			status = "expired"
		}
		canApprove := status == "proposed" && !view.Busy && g.done == nil && !g.refreshing && ready && !g.goal.NeedsReview && writeAllowed && !pending && pendingErr == nil && (g.controlMode != "defense" || a.Role == "defense")
		if status == "proposed" && !writeAllowed && view.Message == "" {
			view.Message = "请在工具助手权限设置启用游戏动作写入"
		}
		canReview := slices.Contains([]string{"unknown", "unverified", "partial"}, status) && ready && g.world.SessionID == a.SessionID && g.world.ObservedAt > a.UpdatedAt && !view.Busy && g.done == nil
		view.Actions = append(view.Actions, GameActionView{ID: a.ID, Name: a.Name, Role: a.Role, SessionID: a.SessionID, Status: status, Args: string(a.Args), Preview: string(a.Preview), Receipt: string(a.Receipt), Message: a.Message, CanApprove: canApprove, CanRecover: canRecover && !view.Busy && g.done == nil && !g.refreshing, CanReview: canReview})
	}
	return view
}

// specialistActionProposal 职责：捕获可信角色与预演上下文；使用：MCP 返回 executable=true 后生成待审批记录；边界：模型传入的身份、操作编号或执行要求不被采用。
func (g *GameAssistantService) specialistActionProposal(owner, goal, task, role string, world gamebridge.WorldObservation) func(context.Context, string, map[string]any, map[string]any) (string, error) {
	g.mu.Lock()
	if g.controlID == "" {
		g.controlID = uuid.NewString()
	}
	control, version := g.controlID, g.goal.PlanVersion
	g.mu.Unlock()
	return func(ctx context.Context, name string, args, result map[string]any) (string, error) {
		data, ok := result["data"].(map[string]any)
		if !ok || data["executable"] != true {
			return "", nil
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		current, valid := gameOwnerIdentity()
		if ctx.Err() != nil || !valid || current != owner || g.closed || g.controlID != control || g.id != goal || g.goal.PlanVersion != version || g.goal.NeedsReview || g.goal.BoundSessionID != world.SessionID {
			return "", errors.New("预演期间目标或控制权已变化")
		}
		payload, err := json.Marshal(args)
		if err != nil {
			return "", err
		}
		preview, err := json.Marshal(data)
		if err != nil {
			return "", err
		}
		observation, err := json.Marshal(world)
		if err != nil {
			return "", err
		}
		now := time.Now()
		a := agentModel.GameAction{ID: uuid.NewString(), Owner: owner, GoalID: goal, SessionID: world.SessionID, TaskID: task, Role: role, Name: name, PlanVersion: version, ControlID: control, Status: "proposed", Args: payload, Preview: preview, World: observation, CreatedAt: now.UnixMilli(), UpdatedAt: now.UnixMilli(), ExpiresAt: now.Add(2 * time.Minute).UnixMilli()}
		if err := store.CreateGameAction(a); err != nil {
			return "", err
		}
		g.startActionMonitorLocked(owner, goal, world.SessionID)
		return a.ID, nil
	}
}

// ApproveGameAction 职责：提交玩家确认的具体动作；使用：页面审批；边界：同一动作只提交一次，任何失败后按原编号查回。
func (g *GameAssistantService) ApproveGameAction(id string) error {
	owner, valid := gameOwnerIdentity()
	if !valid {
		return errors.New("无法确认游戏助手身份")
	}
	a, err := store.LoadGameAction(owner, id)
	if err != nil {
		return err
	}
	release, err := gamebridge.AcquireMutation()
	if err != nil {
		return err
	}
	defer release()
	g.mu.Lock()
	if err = g.validateActionLocked(a); err != nil {
		g.mu.Unlock()
		return err
	}
	if pending, err := store.HasUnresolvedGameAction(a.SessionID); err != nil || pending {
		g.mu.Unlock()
		return errors.New("当前进档有未决动作，请先核对原回执")
	}
	var args map[string]any
	var world gamebridge.WorldObservation
	if json.Unmarshal(a.Args, &args) != nil || json.Unmarshal(a.World, &world) != nil {
		g.mu.Unlock()
		return errors.New("动作记录无法读取")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	g.actionCancel, g.actionDone = cancel, make(chan struct{})
	wasDefense := g.controlMode == "defense"
	if !wasDefense {
		g.controlMode, g.controlMessage = "normal", "已取得机甲及库存独占控制权"
	}
	g.mu.Unlock()
	g.emitUpdated()
	defer g.finishGameAction(cancel)
	sent := false
	result, callErr := gamebridge.SubmitObserved(ctx, a.Name, a.SessionID, a.ID, args, world, func(data map[string]any) error {
		g.mu.Lock()
		defer g.mu.Unlock()
		active, err := g.threat.Observe(a.SessionID, data)
		if err != nil {
			g.controlMode, g.controlMessage = "paused", err.Error()
			return err
		}
		if active {
			g.controlMode, g.controlMessage = "defense", "黑雾敌情已触发，普通动作冻结"
			if a.Role != "defense" {
				g.controlID = ""
				return errors.New(g.controlMessage)
			}
		} else if wasDefense {
			g.controlMode, g.controlMessage = "review", "敌情解除，请复核现场与阶段计划"
			g.controlID = ""
			g.goal.NeedsReview = true
			return errors.Join(errors.New(g.controlMessage), g.persistGoalLocked())
		}
		return nil
	}, func(send func() error) error {
		g.mu.Lock()
		defer g.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := g.validateActionLocked(a); err != nil {
			return err
		}
		a.Status = "submitting"
		if err := store.TransitionGameAction(a, "proposed"); err != nil {
			return err
		}
		sent = true
		return send()
	})
	if !sent {
		a.Status = "blocked"
		if callErr != nil {
			a.Message = callErr.Error()
		}
		return errors.Join(callErr, store.TransitionGameAction(a, "proposed"))
	}
	return g.shared.settleGameAction(a, result, callErr)
}

// validateActionLocked 职责：核对当前目标、控制版本及实际权限；使用：审批和提交前二次核对；边界：必须持有 g.mu。
func (g *GameAssistantService) validateActionLocked(a agentModel.GameAction) error {
	owner, valid := gameOwnerIdentity()
	if !valid || owner != a.Owner || g.closed || g.done != nil || g.refreshing || g.id != a.GoalID || g.goal.PlanVersion != a.PlanVersion || g.controlID == "" || g.controlID != a.ControlID || a.Status != "proposed" || a.ExpiresAt <= time.Now().UnixMilli() || g.goal.NeedsReview || g.goal.BoundSessionID != a.SessionID || g.world.SessionID != a.SessionID || g.worldViewLocked().Status != "ready" || !g.gameActionAllowed("execute_game_action") {
		return errors.New("动作已过期、控制权已变化或写入权限未启用，请重新预演")
	}
	if g.controlMode == "defense" && a.Role != "defense" {
		return errors.New("防御控制期间普通动作已冻结")
	}
	return nil
}

// finishGameAction 职责：释放本次控制生命周期；使用：提交及回执恢复；边界：任何异常都解除运行占用，保留未决台账。
func (g *GameAssistantService) finishGameAction(cancel context.CancelFunc) {
	cancel()
	g.mu.Lock()
	close(g.actionDone)
	g.actionDone = nil
	g.actionCancel = nil
	if g.controlMode == "normal" {
		g.controlMode, g.controlMessage = "paused", "动作已返回，请核对回执"
	}
	g.mu.Unlock()
	g.emitUpdated()
	g.maybeStartDefenseCheck()
}

// settleGameAction 职责：验证操作身份及插件状态并更新原台账；使用：首次提交和回执查询；边界：通信错误为未知，不能视为执行失败后重试。
func (s *AgentService) settleGameAction(a agentModel.GameAction, result map[string]any, callErr error) error {
	previous := a.Status
	status, _ := result["status"].(string)
	if callErr != nil || result["sessionId"] != a.SessionID || result["operationId"] != a.ID || !slices.Contains([]string{"pending", "applied", "partial", "rejected", "unchanged", "satisfied", "unverified"}, status) {
		a.Status = "unknown"
		if previous == "pending" {
			a.Status = "pending"
		}
		a.Message = "无法确认原动作结果，请查询回执"
		if callErr != nil {
			a.Message = callErr.Error()
		} else {
			callErr = errors.New(a.Message)
		}
	} else {
		a.Status = status
		a.Message, _ = result["message"].(string)
		a.Receipt, _ = json.Marshal(result)
	}
	return errors.Join(callErr, store.TransitionGameAction(a, previous))
}

// RecoverGameAction 职责：以原会话编号和原操作编号查回动作；使用：未知、待完成或部分完成；边界：绝不重新提交原动作。
func (g *GameAssistantService) RecoverGameAction(id string) error {
	owner, valid := gameOwnerIdentity()
	if !valid {
		return errors.New("无法确认游戏助手身份")
	}
	a, err := store.LoadGameAction(owner, id)
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"submitting", "pending", "unverified", "unknown", "partial"}, a.Status) {
		return errors.New("当前动作无需查回")
	}
	release, err := gamebridge.AcquireMutation()
	if err != nil {
		return err
	}
	defer release()
	g.mu.Lock()
	if g.closed || g.done != nil || g.actionDone != nil || g.refreshing || !g.gameActionAllowed("get_game_action_result") {
		g.mu.Unlock()
		return errors.New("当前无法查询游戏回执")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	g.actionCancel, g.actionDone = cancel, make(chan struct{})
	g.controlMode, g.controlMessage = "review", "核对原操作回执"
	g.mu.Unlock()
	g.emitUpdated()
	defer g.finishGameAction(cancel)
	result, err := gamebridge.Call(ctx, "", "result", a.SessionID, a.ID, nil)
	return g.shared.settleGameAction(a, result, err)
}

// ReviewGameAction 职责：记录玩家现场核对后的人工结算；使用：回执无法确认时的恢复；边界：不标记原动作成功，不允许仍 pending 的操作解除锁。
func (g *GameAssistantService) ReviewGameAction(id string) error {
	owner, valid := gameOwnerIdentity()
	if !valid {
		return errors.New("无法确认游戏助手身份")
	}
	a, err := store.LoadGameAction(owner, id)
	if err != nil {
		return err
	}
	release, err := gamebridge.AcquireMutation()
	if err != nil {
		return err
	}
	defer release()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.done != nil || g.actionDone != nil || g.refreshing || !slices.Contains([]string{"unknown", "unverified", "partial"}, a.Status) || g.worldViewLocked().Status != "ready" || g.world.SessionID != a.SessionID || g.world.ObservedAt <= a.UpdatedAt {
		return errors.New("请先查询原回执，再刷新同一进档并核对现场")
	}
	g.controlID = ""
	g.goal.NeedsReview = g.goal.BoundSessionID != ""
	if err := g.persistGoalLocked(); err != nil {
		return err
	}
	previous := a.Status
	a.Status = "reviewed"
	a.Message = "玩家已核对现场，原执行结果仍以上述回执为准"
	return store.TransitionGameAction(a, previous)
}

// startActionMonitorLocked 职责：在已获预演的目标空闲期间定期核对敌情；使用：首次待审批动作；边界：不与模型或桥接动作争用连接，停止或切档后退出。
func (g *GameAssistantService) startActionMonitorLocked(owner, goal, session string) {
	if g.monitorCancel != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.defenseCheckStarted = false
	g.monitorCancel = cancel
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		defer cancel()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			g.mu.Lock()
			if ctx.Err() != nil {
				g.mu.Unlock()
				return
			}
			current, valid := gameOwnerIdentity()
			if g.closed || !valid || current != owner || g.id != goal || g.goal.BoundSessionID != session {
				g.monitorCancel = nil
				g.mu.Unlock()
				return
			}
			idle := g.done == nil && g.actionDone == nil && !g.refreshing
			g.mu.Unlock()
			if idle {
				readCtx, stop := context.WithTimeout(ctx, 3*time.Second)
				_, _ = g.refreshWorld(readCtx)
				stop()
				g.maybeStartDefenseCheck()
			}
		}
	}()
}

// maybeStartDefenseCheck 职责：在单场敌情触发后唤醒一次防御角色；使用：预检与空闲监测；边界：只授予防御查询能力，模型不可自行下达攻击命令。
func (g *GameAssistantService) maybeStartDefenseCheck() {
	g.mu.Lock()
	if g.controlMode != "defense" {
		g.defenseCheckStarted = false
		g.mu.Unlock()
		return
	}
	if g.closed || g.monitorCancel == nil || g.defenseCheckStarted || g.done != nil || g.refreshing || g.actionDone != nil || g.lastTask == "" {
		g.mu.Unlock()
		return
	}
	g.mu.Unlock()
	available, _, err := g.currentSpecialistScope("defense")
	if err != nil {
		return
	}
	var caps []string
	for _, cap := range available.capabilities {
		if cap.Kind == "query" {
			caps = append(caps, cap.Name)
		}
	}
	if len(caps) == 0 || !g.shared.configured() {
		return
	}
	g.mu.Lock()
	if g.closed || g.monitorCancel == nil || g.controlMode != "defense" || g.defenseCheckStarted || g.done != nil || g.refreshing || g.actionDone != nil || g.world.SessionID != available.sessionID {
		g.mu.Unlock()
		return
	}
	owner, goal, group := g.owner, g.id, g.lastTask
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	g.cancel, g.done = cancel, make(chan struct{})
	g.defenseCheckStarted = true
	args, _ := json.Marshal(specialistArgs{Role: "defense", Brief: "检测到黑雾敌情，请核查当前威胁及防御状态，报告风险和建议，仅查询。", Capabilities: caps})
	g.mu.Unlock()
	g.emitUpdated()
	go func() {
		defer g.finishRun()
		_, err := g.executeSpecialist(ctx, owner, goal, group, llm.ToolCall{Function: llm.ToolCallFunction{Name: specialistToolName, Arguments: string(args)}})
		g.mu.Lock()
		g.status = "idle"
		if err != nil && g.controlMode == "defense" {
			g.controlMessage = "防御核查失败：" + err.Error()
		}
		_ = g.persistGoalLocked()
		g.mu.Unlock()
	}()
}
