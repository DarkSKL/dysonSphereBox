package agent

// 文件职责：连接主控会话与只读伴随插件，管理独立模型槽和双视图输出。
// 使用：由统一插件入口注入方法，设置页显式选择模型。边界：规则热路径仅读内存，禁止回退对话槽或账号额度。

import (
	"context"
	"errors"
	"slices"
	"time"

	a "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
	"DysonSphereBox/agent/plugins/companion"
	"DysonSphereBox/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// CompanionStateDTO 职责：展示规则状态和可选短建议；使用：Wails 与外窗；边界：不包含原始对话或推理过程。
type CompanionStateDTO companion.State

// GetCompanionModel 职责：返回明确配置的槽；使用：设置回显；边界：空值代表只使用规则。
func (s *AgentService) GetCompanionModel() (PlanningModelDTO, error) {
	slot, err := s.modelSlot(a.ConfigKeyCompanionModel)
	if slot.Provider == a.AccountProvider {
		return PlanningModelDTO{}, errors.New("伴随不使用账号模型")
	}
	return slot.PlanningModelDTO, err
}

// SetCompanionModel 职责：单独授权或撤销轻量服务；使用：两个空值恢复纯规则；边界：不切换主模型或规划模型。
func (s *AgentService) SetCompanionModel(provider, model string) error {
	if err := s.saveModelSlot(a.ConfigKeyCompanionModel, provider, model); err != nil {
		return err
	}
	err := s.loadCompanionSlot()
	s.publishHarness("companion.model", "")
	return err
}

// loadCompanionSlot 职责：缓存经过配置的引用；使用：启动和显式保存后；边界：读取失败直接禁用语义分支。
func (s *AgentService) loadCompanionSlot() error {
	slot, err := s.modelSlot(a.ConfigKeyCompanionModel)
	if err != nil || slot.Model == "" || slot.Provider == a.AccountProvider {
		s.companionSlot.Store(nil)
		return err
	}
	s.companionSlot.Store(&slot)
	return nil
}

// companionConfigured 职责：无锁判断是否配置；使用：模型调度前；边界：不会触发数据库检查。
func (s *AgentService) companionConfigured() bool { return s.companionSlot.Load() != nil }

// borrowCompanionModel 职责：只借用显式服务；使用：八秒预测上下文；边界：借用过程中变更槽位时撤销调用。
func (s *AgentService) borrowCompanionModel(ctx context.Context) (llm.Config, func(), error) {
	slot := s.companionSlot.Load()
	if slot == nil {
		return llm.Config{}, nil, errors.New("伴随未配置独立模型")
	}
	cfg, release, err := s.borrowSelectedModel(ctx, *slot)
	if err == nil && s.companionSlot.Load() != slot {
		release()
		return llm.Config{}, nil, errors.New("伴随槽已变化")
	}
	return cfg, release, err
}

// currentChatLocked 职责：确定唯一前台聊天，离开页面时保留最近选择；使用：伴随与悬浮卡片；边界：不隐式创建会话。
func (s *AgentService) currentChatLocked() string {
	for _, id := range []string{s.activeChat, s.runningID, s.lastChat} {
		if s.sessions[id] != nil {
			return id
		}
	}
	var newest *sessionState
	for _, id := range s.order {
		if st := s.sessions[id]; st != nil && (newest == nil || st.updatedAt >= newest.updatedAt) {
			newest = st
		}
	}
	if newest != nil {
		return newest.id
	}
	return ""
}

// companionSignals 职责：聚合当前运行、审批与游戏警报；使用：事件到达后；边界：不查询数据库或游戏。
func (s *AgentService) companionSignals() companion.Signals {
	s.mu.Lock()
	x := companion.Signals{SessionID: s.currentChatLocked()}
	if st := s.sessions[x.SessionID]; st != nil {
		x.Status, x.Running = st.status, st.running
	}
	now := time.Now().UnixMilli()
	for op, until := range s.proposals {
		if until <= now {
			delete(s.proposals, op)
			continue
		}
		x.Pending = true
		if x.ApprovalUntil == 0 || until < x.ApprovalUntil {
			x.ApprovalUntil = until
		}
	}
	s.mu.Unlock()
	world := s.gameManager().Snapshot()
	x.Threat = world.Threat != nil && world.Threat.Active
	if v := world.Summary; v != nil {
		x.LowEnergy = v.Mecha != nil && v.Mecha.EnergyRatio != nil && *v.Mecha.EnergyRatio < 0.20
		x.Shortage = v.LocalPower != nil && v.LocalPower.Shortage
	}
	return x
}

// completedTurn 职责：提取一轮已完成的可见问答；使用：显式开启语义旁路之后；边界：排除工具结果、推理文本、旧回复和跨会话配对。
func (s *AgentService) completedTurn(id string, revision uint64) (string, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.sessions[id]
	if s.closed || st == nil || st.assistantType != "game" || s.currentChatLocked() != id || st.answerRevision != revision {
		return "", "", false
	}
	var answer string
	for i := len(st.messages) - 1; i >= 0; i-- {
		m := st.messages[i]
		if m.GroupID != st.activeGroupID {
			break
		}
		if answer == "" && m.Role == "assistant" && m.Kind == "final" && m.Status == "done" && !m.IsError {
			answer = m.Content
		}
		if m.Role == "user" {
			return m.Content, answer, answer != ""
		}
	}
	return "", "", false
}

// signalChat 职责：转发离散 Fast 状态；使用：会话锁外；边界：每个文字片段不触发额外规则计算。
func (s *AgentService) signalChat(d sessionDelta, completed bool) {
	h := s.kernel.Load()
	if h == nil {
		return
	}
	topic := "chat.state"
	switch {
	case completed:
		topic = "chat.completed"
	case d.Role == "user":
		topic = "chat.start"
	case d.MessageID != "":
		return
	}
	h.rt.Events.Publish(harness.Event{Topic: topic, ID: d.SessionID, Version: d.Revision, State: d.SessionStatus})
}

// emitCompanion 职责：发布已去重的表情与短建议；使用：插件回调；边界：关闭后不再推送，不引入第二个对话循环。
func (s *AgentService) emitCompanion(state companion.State) {
	s.feedback.Store(&state)
	s.mu.Lock()
	closed := s.closed
	s.mu.Unlock()
	if closed {
		return
	}
	dto := CompanionStateDTO(state)
	s.surface("expression", "", state.Expression)
	s.surface("companion", state.SessionID, dto)
	if ctx := core.GLOBAL.RuntimeContext; ctx != nil {
		runtime.EventsEmit(ctx, a.EventCompanionUpdated, dto)
	}
}

// GetCompanionState 职责：返回最新只读伴随状态；使用：两个视图首次加载；边界：不得把上一会话的建议发送到另一聊天。
func (s *AgentService) GetCompanionState(sessionID string) CompanionStateDTO {
	state := s.feedback.Load()
	if state == nil {
		return CompanionStateDTO{Source: "rule", Suggestions: []string{}}
	}
	dto := CompanionStateDTO(*state)
	dto.Suggestions = slices.Clone(state.Suggestions)
	if sessionID != "" && dto.SessionID != sessionID {
		dto.Suggestions = []string{}
		if dto.Source == "model" {
			dto.Source, dto.Expression, dto.Hint = "rule", "idle", "在这里陪你"
		}
	}
	return dto
}

// surface 职责：通知独立外窗通道；使用：发布不可变业务变更；边界：由应用生命周期注入，无窗口时为空。
func (s *AgentService) surface(topic, id string, value any) {
	if s.Deps.Surface != nil {
		s.Deps.Surface(topic, id, value)
	}
}
