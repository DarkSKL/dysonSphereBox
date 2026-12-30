package agent

// 文件职责：维护游戏助手的长期目标、计划与独立历史恢复。
// 使用：游戏助手提交消息、切换目标、规划变更和终态记录；边界：数据库只保存已提交的状态，恢复后不自动启动模型或游戏动作。

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	agentConstant "DysonSphereBox/constant/agent"
	"DysonSphereBox/helper/agent/store"
	"DysonSphereBox/helper/agent/toolkit"
	"DysonSphereBox/helper/gamebridge"
	agentModel "DysonSphereBox/model/agent"
)

// GoalStage 职责：描述计划中的可核验阶段；使用：模型制定计划与页面展示；边界：P5 的阶段仅为待执行规划，不能以模型文本标记为已完成。
type GoalStage struct {
	// ID 职责：目标或阶段标识；使用：选择和依赖关联；边界：在所属目标内唯一。
	ID string `json:"id"`
	// Title 职责：阶段标题；使用：计划展示；边界：模型草案文字。
	Title string `json:"title"`
	// Objective 职责：目标内容；使用：规划与界面；边界：阶段目标仅为待执行计划。
	Objective string `json:"objective"`
	// DependsOn 职责：前置阶段标识；使用：依赖图验证；边界：禁止环路和缺失依赖。
	DependsOn []string `json:"dependsOn"`
	// Criteria 职责：阶段验收条件；使用：实际执行后的核验；边界：计划标准不等于完成事实。
	Criteria []string `json:"criteria"`
}

// GameGoalView 职责：描述目标及计划版本；使用：游戏助手页面；边界：进档标识需经当前世界重新核对。
type GameGoalView struct {
	// ID 职责：目标或阶段标识；使用：选择和依赖关联；边界：在所属目标内唯一。
	ID string `json:"id"`
	// Objective 职责：目标内容；使用：规划与界面；边界：阶段目标仅为待执行计划。
	Objective string `json:"objective"`
	// PlanVersion 职责：计划版本；使用：展示计划变更；边界：仅保存成功后递增。
	PlanVersion int `json:"planVersion"`
	// Stages 职责：阶段计划；使用：阶段列表和依赖；边界：只描述计划，不记录虚假完成。
	Stages []GoalStage `json:"stages"`
	// BoundSessionID 职责：目标关联的进档标识；使用：世界核对；边界：换档后需要玩家重新绑定。
	BoundSessionID string `json:"boundSessionId"`
	// BoundSaveRef 职责：插件存档引用；使用：存档显示；边界：允许为空。
	BoundSaveRef string `json:"boundSaveRef"`
	// NeedsReview 职责：计划是否需复核；使用：绑定变更及恢复；边界：旧进档进度不得作为当前事实。
	NeedsReview bool `json:"needsReview"`
	// UpdatedAt 职责：最近更新时间；使用：恢复排序；边界：服务端毫秒时间。
	UpdatedAt int64 `json:"updatedAt"`
}

// GameGoalSummary 职责：描述已保存的目标列表项；使用：选择历史目标；边界：仅当前玩家的记录可见。
type GameGoalSummary struct {
	// ID 职责：目标或阶段标识；使用：选择和依赖关联；边界：在所属目标内唯一。
	ID string `json:"id"`
	// Objective 职责：目标内容；使用：规划与界面；边界：阶段目标仅为待执行计划。
	Objective string `json:"objective"`
	// Status 职责：最近规划状态；使用：目标历史展示；边界：运行态不跨重启继续。
	Status string `json:"status"`
	// Active 职责：当前选择标记；使用：历史入口回显；边界：按玩家隔离。
	Active bool `json:"active"`
	// PlanVersion 职责：计划版本；使用：展示计划变更；边界：仅保存成功后递增。
	PlanVersion int `json:"planVersion"`
	// UpdatedAt 职责：最近更新时间；使用：恢复排序；边界：服务端毫秒时间。
	UpdatedAt int64 `json:"updatedAt"`
}

// savedGoalState 职责：保存目标完整计划、最后可靠观测和消息历史；使用：数据库 JSON 快照；边界：旧观测恢复后只可作为历史数据。
type savedGoalState struct {
	View      GameGoalView                 `json:"view"`
	LastWorld *gamebridge.WorldObservation `json:"lastWorld,omitempty"`
	Messages  []ChatMessage                `json:"messages"`
}

// ensureGoalLoadedLocked 职责：按玩家加载活动目标一次；使用：读取或提交前持有 g.mu 时；边界：身份切换时清空旧内存世界，未完成的运行不会自动重放。
func (g *GameAssistantService) ensureGoalLoadedLocked(owner string) error {
	if g.loaded && g.owner == owner {
		return nil
	}
	if g.done != nil || g.actionDone != nil {
		return errors.New("上一会话仍在退出")
	}
	saved, err := store.LoadActiveGameGoal(owner)
	if err != nil {
		return err
	}
	if g.owner != "" && g.id != "" {
		g.registry.ForgetChain(g.owner, g.id)
	}
	if err := g.restoreGoalLocked(owner, saved); err != nil {
		return err
	}
	g.world = gamebridge.WorldObservation{}
	g.worldStatus, g.worldError = "", ""
	g.loaded = true
	return nil
}

// restoreGoalLocked 职责：从已核验归属的记录恢复目标；使用：活动目标读取或历史选择；边界：运行状态变为中断，旧世界绑定保持待核对。
func (g *GameAssistantService) restoreGoalLocked(owner string, saved *agentModel.GameGoal) error {
	var state savedGoalState
	if saved != nil {
		if err := json.Unmarshal(saved.Data, &state); err != nil {
			return err
		}
		state.View.ID, state.View.Objective, state.View.PlanVersion, state.View.UpdatedAt = saved.ID, saved.Objective, saved.PlanVersion, saved.UpdatedAt
		if state.View.BoundSessionID != "" {
			state.View.NeedsReview = true
		}
		for i := range state.Messages {
			if state.Messages[i].Status == "running" {
				state.Messages[i].Status = "canceled"
				state.Messages[i].Content += "（应用曾退出，任务结果需重新核对）"
			}
		}
	}
	g.owner, g.lastTask, g.id, g.status = owner, "", "", agentConstant.StatusIdle
	g.controlID = ""
	if g.monitorCancel != nil {
		g.monitorCancel()
		g.monitorCancel = nil
	}
	g.controlMode, g.controlMessage = "paused", "请核对当前进档及动作"
	g.defenseCheckStarted = false
	g.goal, g.lastWorld, g.messages, g.createdAt = GameGoalView{}, nil, nil, 0
	g.persistenceError = ""
	if saved != nil {
		g.id, g.goal, g.lastWorld, g.messages, g.createdAt = saved.ID, state.View, state.LastWorld, state.Messages, saved.CreatedAt
		g.status = saved.Status
		if g.status == agentConstant.StatusThinking || g.status == agentConstant.StatusCallingTool {
			g.status = "interrupted"
			g.goal.NeedsReview = true
		}
	}
	return nil
}

// persistGoalLocked 职责：原子写入当前目标的一致快照；使用：目标、计划、消息或世界绑定发生变化时；边界：失败后保留内存并向读取方暴露错误。
func (g *GameAssistantService) persistGoalLocked() error {
	if g.id == "" {
		return nil
	}
	now := time.Now().UnixMilli()
	if g.createdAt == 0 {
		g.createdAt = now
	}
	g.goal.UpdatedAt = now
	payload, err := json.Marshal(savedGoalState{View: g.goal, LastWorld: g.lastWorld, Messages: g.messages})
	if err == nil {
		err = store.SaveGameGoal(agentModel.GameGoal{ID: g.id, Owner: g.owner, Active: true, Objective: g.goal.Objective, Status: g.status, PlanVersion: g.goal.PlanVersion, Data: payload, CreatedAt: g.createdAt, UpdatedAt: now})
	}
	if err != nil {
		g.persistenceError = err.Error()
		return err
	}
	g.persistenceError = ""
	return nil
}

// ListGoals 职责：列出当前玩家历史目标；使用：目标恢复入口；边界：只返回摘要，不能读取其他账号目标。
func (g *GameAssistantService) ListGoals() ([]GameGoalSummary, error) {
	owner, valid := gameOwnerIdentity()
	if !valid {
		return nil, errors.New("无法确认游戏助手身份")
	}
	records, err := store.ListGameGoals(owner)
	if err != nil {
		return nil, err
	}
	result := make([]GameGoalSummary, 0, len(records))
	for _, record := range records {
		result = append(result, GameGoalSummary{ID: record.ID, Objective: record.Objective, Status: record.Status, Active: record.Active, PlanVersion: record.PlanVersion, UpdatedAt: record.UpdatedAt})
	}
	return result, nil
}

// OpenGoal 职责：恢复选定目标及计划历史；使用：前端历史列表；边界：只能在空闲状态切换，不自动继续旧动作。
func (g *GameAssistantService) OpenGoal(id string) error {
	owner, valid := gameOwnerIdentity()
	if !valid {
		return errors.New("无法确认游戏助手身份")
	}
	g.mu.Lock()
	if g.closed || g.done != nil || g.refreshing || g.actionDone != nil {
		g.mu.Unlock()
		return errors.New("请等待当前运行退出后再切换目标")
	}
	if err := g.ensureGoalLoadedLocked(owner); err != nil {
		g.mu.Unlock()
		return err
	}
	if id == g.id {
		g.mu.Unlock()
		return nil
	}
	if g.persistenceError != "" {
		if err := g.persistGoalLocked(); err != nil {
			g.mu.Unlock()
			return err
		}
	}
	saved, err := store.ActivateGameGoal(owner, strings.TrimSpace(id))
	if err != nil {
		g.mu.Unlock()
		return err
	}
	previousID := g.id
	err = g.restoreGoalLocked(owner, saved)
	if err != nil {
		// 目标数据解析失败时恢复原活动指针，避免丢失用户当前目标的选择。
		var rollbackErr error
		if previousID != "" {
			_, rollbackErr = store.ActivateGameGoal(owner, previousID)
		} else {
			rollbackErr = store.ArchiveGameGoal(owner, saved.ID)
		}
		if rollbackErr != nil {
			g.loaded = false
			err = errors.Join(err, rollbackErr)
		}
		g.mu.Unlock()
		return err
	}
	g.registry.ForgetChain(owner, previousID)
	g.loaded = true
	g.mu.Unlock()
	g.emitUpdated()
	return nil
}

// planningContextLocked 职责：生成目标及世界数据作为模型输入；使用：注册新规划轮次；边界：恢复历史和当前观测明确区分，旧进档数据不作当前事实。
func (g *GameAssistantService) planningContextLocked() string {
	if g.id == "" && g.world.SessionID == "" {
		return ""
	}
	world := g.worldViewLocked()
	data := map[string]any{"goal": modelGoalContext(g.goal), "worldStatus": world.Status, "needsReview": world.NeedsReview}
	if actions, err := store.ListGameActions(g.owner, g.id); err == nil {
		summaries := []map[string]any{}
		for _, a := range actions {
			if len(summaries) >= 5 {
				break
			}
			if a.GoalID != g.id || a.Status == "proposed" {
				continue
			}
			receipt, _ := toolkit.TruncateBytes(string(a.Receipt), 400, "[已截断]")
			summaries = append(summaries, map[string]any{"operationId": a.ID, "sessionId": a.SessionID, "name": a.Name, "status": a.Status, "receipt": receipt, "currentSession": a.SessionID == world.SessionID && world.Status == "ready"})
		}
		if len(summaries) > 0 {
			data["gameActionReceipts"] = summaries
		}
	}
	if world.Status == "ready" && (g.goal.BoundSessionID == "" || g.goal.BoundSessionID == g.world.SessionID) {
		data["currentObservation"] = modelWorldContext(g.world)
	}
	if g.lastTask == "" && len(g.messages) > 0 {
		// 仅恢复近期历史对话文本，避免将已结束的工具调用当作新请求或重放。
		first := max(0, len(g.messages)-4)
		history := make([]map[string]string, 0, len(g.messages)-first)
		for _, m := range g.messages[first:] {
			if m.Role == "user" || m.Role == "assistant" {
				text, _ := toolkit.TruncateBytes(m.Content, 400, "[已截断]")
				history = append(history, map[string]string{"role": m.Role, "content": text, "status": m.Status})
			}
		}
		data["historicalConversation"] = history
		data["historyIsSummary"] = true
	}
	raw, _ := json.Marshal(data)
	return string(raw)
}
