package agent

// 文件职责：管理游戏助手当前观测与目标绑定状态。
// 使用：前端刷新和模型只读观测；边界：观测不代表控制权、旧进档或过期快照不能用于当前任务执行。

import (
	"context"
	"errors"
	"strconv"
	"time"

	"DysonSphereBox/helper/gamebridge"
)

// worldMaxAge 职责：限制当前世界观测有效时间；使用：规划及绑定前检查；边界：超时只保留历史事实。
const worldMaxAge = 30 * time.Second

// GameWorldView 职责：展示当前游戏桥观测状态；使用：前端世界面板；边界：不暴露过期数据为实时状态。
type GameWorldView struct {
	// Status 职责：观测状态；使用：页面控制及规划；边界：过期和失联时不可视为新事实。
	Status string `json:"status"`
	// Error 职责：观测错误提示；使用：界面回显；边界：只显示当前失败原因。
	Error string `json:"error"`
	// SessionID 职责：单次进档标识；使用：绑定与重新核验；边界：不跨进档。
	SessionID string `json:"sessionId"`
	// SaveRef 职责：插件返回的存档引用；使用：展示；边界：可为空。
	SaveRef string `json:"saveRef"`
	// Phase 职责：游戏阶段；使用：世界状态显示；边界：菜单等阶段没有活动进档。
	Phase string `json:"phase"`
	// Mode 职责：游戏模式；使用：状态显示；边界：不表示写入权限。
	Mode string `json:"mode"`
	// Tick 职责：游戏刻字符串；使用：观测与回退核对；边界：不转换为浮点。
	Tick string `json:"tick"`
	// PlanetID 职责：星球 ID；使用：位置回显；边界：太空允许为空。
	PlanetID *int `json:"planetId"`
	// ObservedAt 职责：读取完成时间；使用：新鲜度判断；边界：本机毫秒时间。
	ObservedAt int64 `json:"observedAt"`
	// NeedsReview 职责：目标关联是否需复核；使用：显示切档或旧计划状态；边界：不能据此自动执行。
	NeedsReview bool `json:"needsReview"`
}

// worldViewLocked 职责：计算最新观测有效性和绑定差异；使用：持锁生成快照；边界：旧进档标识或时钟回退需要重新核对。
func (g *GameAssistantService) worldViewLocked() GameWorldView {
	w := g.world
	status := g.worldStatus
	message := g.worldError
	if status == "" {
		status = "unknown"
	}
	if g.refreshing {
		status = "refreshing"
	} else if status == "ready" && !g.worldReadAllowed() {
		status = "unavailable"
		message = "游戏只读查询权限未启用"
	} else if status == "ready" && time.Since(time.UnixMilli(w.ObservedAt)) > worldMaxAge {
		status = "stale"
	}
	review := g.goal.NeedsReview || (g.goal.BoundSessionID != "" && (status != "ready" || w.SessionID != g.goal.BoundSessionID))
	return GameWorldView{Status: status, Error: message, SessionID: w.SessionID, SaveRef: w.SaveRef, Phase: w.Phase, Mode: w.Mode, Tick: w.Tick, PlanetID: w.PlanetID, ObservedAt: w.ObservedAt, NeedsReview: review}
}

// RefreshWorld 职责：按玩家主动请求刷新只读世界状态；使用：前端世界面板；边界：无进档或桥接失联返回明确状态，不能修改游戏。
func (g *GameAssistantService) RefreshWorld() error {
	_, err := g.refreshWorld(context.Background())
	return err
}

// refreshWorld 职责：在当前权限下获取同连接世界快照；使用：前端或主模型；边界：并发刷新拒绝，身份变化后的结果丢弃。
func (g *GameAssistantService) refreshWorld(parent context.Context) (GameWorldView, error) {
	owner, valid := gameOwnerIdentity()
	if !valid || g.shared == nil {
		return GameWorldView{}, errors.New("无法确认游戏助手身份")
	}
	if !g.worldReadAllowed() {
		return GameWorldView{}, errors.New("游戏只读查询权限未启用")
	}
	g.mu.Lock()
	if g.closed || g.refreshing || g.actionDone != nil {
		g.mu.Unlock()
		return GameWorldView{}, errors.New("世界观测正在执行或服务已关闭")
	}
	if err := g.ensureGoalLoadedLocked(owner); err != nil {
		g.mu.Unlock()
		return GameWorldView{}, err
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	g.refreshing = true
	g.worldCancel = cancel
	g.mu.Unlock()
	g.emitUpdated()
	observe := gamebridge.ObserveWorld
	if g.observeWorld != nil {
		observe = g.observeWorld
	}
	observed, err := observe(ctx)
	cancel()
	g.mu.Lock()
	g.refreshing = false
	g.worldCancel = nil
	current, valid := gameOwnerIdentity()
	if !valid || current != owner || g.closed {
		g.mu.Unlock()
		return GameWorldView{}, errors.New("观测期间身份或服务状态已变化")
	}
	if err != nil {
		g.worldStatus, g.worldError = "unavailable", err.Error()
		g.controlID = ""
		if g.controlMode != "defense" {
			g.controlMode, g.controlMessage = "paused", "游戏桥失联，待重新预演"
		}
	} else if observed.SessionID == "" {
		g.world = observed
		g.worldStatus, g.worldError = "no_world", ""
		g.controlID = ""
	} else if g.lastWorld != nil && g.lastWorld.SessionID == observed.SessionID && worldTickRewound(g.lastWorld.Tick, observed.Tick) {
		g.goal.NeedsReview = true
		g.controlID = ""
		err = errors.New("同一进档的游戏时钟回退，请重新核对插件会话")
		g.worldStatus, g.worldError = "unavailable", err.Error()
		if g.id != "" {
			_ = g.persistGoalLocked()
		}
	} else {
		g.world = observed
		g.worldStatus, g.worldError = "ready", ""
		if observed.Threat != nil {
			active, threatErr := g.threat.Observe(observed.SessionID, observed.Threat)
			if threatErr != nil {
				g.controlMode, g.controlMessage = "paused", threatErr.Error()
				g.controlID = ""
			} else if active {
				if g.controlMode != "defense" {
					g.controlID = ""
				}
				g.controlMode, g.controlMessage = "defense", "黑雾威胁已触发，冻结普通动作"
			} else if g.controlMode == "defense" {
				g.defenseCheckStarted = false
				g.controlID = ""
				g.controlMode, g.controlMessage = "review", "敌情解除，请核对现场与阶段计划"
				g.goal.NeedsReview = g.goal.BoundSessionID != ""
			}
		}
		if g.goal.BoundSessionID != "" {
			if g.goal.BoundSessionID != observed.SessionID {
				g.goal.NeedsReview = true
				g.controlID = ""
			} else {
				copy := observed
				g.lastWorld = &copy
			}
		}
		if g.id != "" {
			if saveErr := g.persistGoalLocked(); saveErr != nil {
				err = saveErr
			}
		}
	}
	view := g.worldViewLocked()
	g.mu.Unlock()
	g.emitUpdated()
	return view, err
}

// worldReadAllowed 职责：使用既有工具权限验证固定世界读取入口；使用：刷新与模型工具目录；边界：不会绕过游戏组隐藏和执行权限。
func (g *GameAssistantService) worldReadAllowed() bool {
	spec, ok := g.shared.findToolSpec("query_game_tool")
	snapshot, err := g.shared.loadVisibilitySnapshot()
	return ok && err == nil && g.shared.isToolAvailable(spec, snapshot)
}

// BindCurrentWorld 职责：经玩家确认将目标关联当前单次进档；使用：前端绑定或重新绑定按钮；边界：当前观测须新鲜，重新绑定后原计划需要复核，不自动继续旧游戏动作。
func (g *GameAssistantService) BindCurrentWorld() error {
	owner, valid := gameOwnerIdentity()
	if !valid || g.shared == nil || !g.worldReadAllowed() {
		return errors.New("游戏查询权限或身份无效")
	}
	g.mu.Lock()
	if g.closed || g.done != nil || g.refreshing || g.actionDone != nil {
		g.mu.Unlock()
		return errors.New("请等待当前运行结束后绑定世界")
	}
	if err := g.ensureGoalLoadedLocked(owner); err != nil {
		g.mu.Unlock()
		return err
	}
	if g.id == "" || g.worldViewLocked().Status != "ready" {
		g.mu.Unlock()
		return errors.New("请先创建目标并刷新有效游戏状态")
	}
	previous, last := g.goal, g.lastWorld
	changed := g.goal.BoundSessionID != g.world.SessionID
	if changed {
		g.goal.NeedsReview = g.goal.PlanVersion > 0 || g.goal.BoundSessionID != ""
	}
	g.goal.BoundSessionID, g.goal.BoundSaveRef = g.world.SessionID, g.world.SaveRef
	observation := g.world
	g.lastWorld = &observation
	if err := g.persistGoalLocked(); err != nil {
		g.goal, g.lastWorld = previous, last
		g.mu.Unlock()
		return err
	}
	if changed {
		g.controlID = ""
		g.registry.ForgetChain(g.owner, g.id)
		g.lastTask = ""
	}
	g.mu.Unlock()
	g.emitUpdated()
	return nil
}

// worldTickRewound 职责：检查同一进档的历史与当前游戏刻；使用：世界刷新；边界：解析失败不作为可信回退事实，协议层已验证格式。
func worldTickRewound(previous, current string) bool {
	before, e1 := strconv.ParseInt(previous, 10, 64)
	after, e2 := strconv.ParseInt(current, 10, 64)
	return e1 == nil && e2 == nil && after < before
}
