package agent

// 文件职责：对外提供会话切换与长线规划控制，转发黑板快照。
// 使用：主聊天窗口和统一插件装配。边界：不直接运行模型和工具，不在会话锁内执行外部回调。

import (
	"encoding/json"
	"errors"
	"strings"

	a "DysonSphereBox/agent/constant"
	model "DysonSphereBox/agent/model"
	"DysonSphereBox/agent/plugins/coordinator"
	"DysonSphereBox/core"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// SessionBlackboardDTO 职责：公开有界黑板副本；使用：Wails 查询、控制与事件；边界：不包含任务资源或模型配置。
type SessionBlackboardDTO coordinator.Blackboard

// planningSession 职责：验证会话入口并登记短期生产者；使用：所有规划控制；边界：删除后会话不可再由控制接口重建。
func (s *AgentService) planningSession(id string, allowEmpty bool) (string, error) {
	id = strings.TrimSpace(id)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		return "", err
	}
	if s.sessions[id] == nil && (!allowEmpty || id != "") {
		return "", errors.New("会话不存在")
	}
	if !allowEmpty && s.sessions[id].assistantType != "game" {
		return "", errors.New("请在游戏助手中使用规划")
	}
	s.planningCalls.Add(1)
	return id, nil
}

// SetActiveSession 职责：同步唯一前台聊天；使用：页面进入、切换或传空值离开；边界：切离仅取消旧会话规划，不删除其黑板。
func (s *AgentService) SetActiveSession(sessionID string) error {
	id, err := s.planningSession(sessionID, true)
	if err != nil {
		return err
	}
	defer s.planningCalls.Done()
	if err := s.activatePlanner(id); err != nil {
		return err
	}
	s.mu.Lock()
	if id != "" && s.sessions[id] == nil {
		s.mu.Unlock()
		return errors.New("会话已删除")
	}
	changed := s.activeChat != id
	s.activeChat = id
	if id != "" {
		s.lastChat = id
	}
	s.mu.Unlock()
	if changed {
		s.contextLifecycle("switch", id)
	}
	s.publishHarness("chat.focus", id)
	s.surface("focus", id, nil)
	return nil
}

// GetSessionBlackboard 职责：获取当前黑板副本；使用：首次显示及恢复；边界：仅读内存，不触发规划。
func (s *AgentService) GetSessionBlackboard(sessionID string) (SessionBlackboardDTO, error) {
	id, err := s.planningSession(sessionID, false)
	if err != nil {
		return SessionBlackboardDTO{}, err
	}
	defer s.planningCalls.Done()
	b, err := s.coord.Snapshot(id)
	return SessionBlackboardDTO(b), err
}

// SetSessionPlanning 职责：显式启停会话规划；使用：会话设置；边界：开启本身不产生模型请求。
func (s *AgentService) SetSessionPlanning(sessionID string, enabled bool) (SessionBlackboardDTO, error) {
	id, err := s.planningSession(sessionID, false)
	if err != nil {
		return SessionBlackboardDTO{}, err
	}
	defer s.planningCalls.Done()
	if _, err = s.ensureHarness(); err != nil {
		return SessionBlackboardDTO{}, err
	}
	b, err := s.coord.SetEnabled(id, enabled)
	return SessionBlackboardDTO(b), err
}

// TriggerSessionPlan 职责：提交新的长线目标；使用：返回受理时的版本；边界：只有当前会话主动开启规划后才能启动后台模型。
func (s *AgentService) TriggerSessionPlan(sessionID, objective string) (SessionBlackboardDTO, error) {
	id, err := s.planningSession(sessionID, false)
	if err != nil {
		return SessionBlackboardDTO{}, err
	}
	defer s.planningCalls.Done()
	if _, err = s.ensureHarness(); err != nil {
		return SessionBlackboardDTO{}, err
	}
	b, err := s.coord.Trigger(id, objective)
	return SessionBlackboardDTO(b), err
}

// CancelSessionPlanning 职责：暂停计划并等待后台任务退出；使用：用户手动停止；边界：不取消前台聊天和已发送游戏动作。
func (s *AgentService) CancelSessionPlanning(sessionID string) error {
	id, err := s.planningSession(sessionID, false)
	if err != nil {
		return err
	}
	defer s.planningCalls.Done()
	return s.coord.Interrupt(id, "用户已暂停规划")
}

// publishBoard 职责：按版本投递独立黑板快照；使用：协调器锁外通知；边界：退出时仍接收最后一个暂停状态，墓碑与低版本直接丢弃。
func (s *AgentService) publishBoard(b coordinator.Blackboard) {
	raw, err := json.Marshal(b)
	s.mu.Lock()
	if err != nil {
		s.lastError = "黑板编码失败：" + err.Error()
		s.mu.Unlock()
		return
	}
	state := s.sessions[b.SessionID]
	if state == nil || state.boardRevision >= b.Revision {
		s.mu.Unlock()
		return
	}
	state.boardRevision = b.Revision
	row, w := state.toModel(state.updatedAt), s.writer
	s.mu.Unlock()
	if w == nil || !w.Put(row, nil, &model.Blackboard{SessionID: b.SessionID, Revision: b.Revision, Payload: raw, UpdatedAt: b.UpdatedAt}) {
		return
	}
	s.surface("board", b.SessionID, SessionBlackboardDTO(b))
	if ctx := core.GLOBAL.RuntimeContext; ctx != nil {
		runtime.EventsEmit(ctx, a.EventBlackboardUpdated, SessionBlackboardDTO(b))
	}
}

// activatePlanner 职责：同步规划归属；使用：主窗口和宠物；边界：盒子会话只解除旧规划。
func (s *AgentService) activatePlanner(id string) error {
	if kind, _ := s.assistantScopes.Load(id); kind != "game" {
		id = ""
	}
	return s.coord.Activate(id)
}
