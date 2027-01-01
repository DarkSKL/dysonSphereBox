package agent

// 文件职责：将前台聊天、审批和规划以窄接口提供给应用内独立视图。
// 使用：由 ServiceGroup 注入 SurfaceHub，不注册到 Wails。边界：所有写操作仍调用主控已有入口，页面不能指定会话身份或游戏参数。

import (
	"context"
	"errors"
	"sort"

	"DysonSphereBox/agent/toolkit"
	"DysonSphereBox/helper/system/petwindow"
)

// brainSnapshot 职责：生成轻量聊天首帧；使用：打开或校准智脑卡片；边界：只包含当前会话最近消息和待处理动作。
type brainSnapshot struct {
	Session   *SessionDTO       `json:"session"`   // 尚未创建会话时为空。
	Actions   []GameActionDTO   `json:"actions"`   // 只包含当前玩家的操作。
	Companion CompanionStateDTO `json:"companion"` // 当前会话的建议。
}

// SurfaceStage 职责：读取最新游戏档位；使用：监控卡首次展开；边界：不改变权限。
func (g *ServiceGroup) SurfaceStage() string {
	if h := g.kernel.Load(); h != nil {
		return string(h.rt.Stage())
	}
	return string(g.gameStage())
}

// surfaceChat 职责：读取当前会话标识；使用：聚焦和操作前；边界：只在首次访问时恢复数据库，不创建空聊天。
func (s *AgentService) surfaceChat() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.ensureSessionsLoadedLocked(); err != nil {
		return "", err
	}
	return s.currentChatLocked(), nil
}

// SurfaceSnapshot 职责：按焦点生成初始视图；使用：卡片切换和丢帧恢复；边界：不载入其他会话的历史、工具原始参数和推理文本。
func (g *ServiceGroup) SurfaceSnapshot(card string) (string, any, error) {
	s := &g.AgentService
	id, err := s.surfaceChat()
	if err != nil {
		return "", nil, err
	}
	if card == "notes" {
		if kind, _ := s.assistantScopes.Load(id); kind != "game" {
			return "", nil, nil
		}
		b, err := s.GetSessionBlackboard(id)
		return id, b, err
	}
	if card != "brain" {
		return "", nil, errors.New("无效卡片")
	}
	out := brainSnapshot{Actions: []GameActionDTO{}, Companion: s.GetCompanionState(id)}
	if id == "" {
		return "", out, nil
	}
	session, err := s.GetSession(id)
	if err != nil {
		return "", nil, err
	}
	session.Messages = session.Messages[max(0, len(session.Messages)-20):]
	for i := range session.Messages {
		m := &session.Messages[i]
		m.ReasoningContent, m.ToolCalls = "", nil
		m.Content, _ = toolkit.TruncateBytes(m.Content, 4096, "…")
	}
	out.Session = &session
	actions, err := s.ListGameActions(id)
	if err != nil {
		return "", nil, err
	}
	for _, row := range actions {
		switch row.Status {
		case "proposed", "submitting", "pending", "unknown", "partial", "unverified":
			out.Actions = append(out.Actions, row)
		}
	}
	sort.SliceStable(out.Actions, func(i, j int) bool { return out.Actions[i].Status == "proposed" && out.Actions[j].Status != "proposed" })
	out.Actions = out.Actions[:min(len(out.Actions), 12)]
	return id, out, nil
}

// SurfaceCommand 职责：按白名单调用同一主控服务；使用：卡片按钮和输入框；边界：操作号还须通过玩家、聊天归属和原审批 CAS，禁止向模型暴露确认参数。
func (g *ServiceGroup) SurfaceCommand(ctx context.Context, action, value, session string) error {
	if !petwindow.ValidSurfaceAction(action, value) {
		return errors.New("不支持的卡片操作")
	}
	s := &g.AgentService
	if action == "game-stop" {
		return s.EmergencyStopGame()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if action == "game-stage" {
		return s.SetGamePermissionStage(value)
	}
	id, err := s.surfaceChat()
	if err != nil {
		return err
	}
	if id != session {
		return errors.New("前台会话已变化，请重新打开卡片")
	}
	if id == "" {
		if action != "chat-send" && action != "planning-toggle" {
			return errors.New("请先打开聊天")
		}
		kind := "box"
		if action == "planning-toggle" {
			kind = "game"
		}
		created, err := s.CreateAssistantSession("", kind)
		if err != nil {
			return err
		}
		id = created.ID
		s.surface("focus", id, nil)
	}
	switch action {
	case "chat-send", "planning-toggle":
		if err := s.activatePlanner(id); err != nil {
			return err
		}
		if action == "chat-send" {
			return s.SendMessage(id, value)
		}
		_, err = s.SetSessionPlanning(id, value == "true")
		return err
	case "chat-cancel":
		return s.CancelSession(id)
	case "action-approve", "action-reject", "action-recover":
		row, loadErr := s.ownedAction(value)
		if loadErr != nil || row.ChatSessionID != id {
			return errors.New("操作不存在或不属于当前会话")
		}
		switch action {
		case "action-approve":
			_, err = s.approveGameAction(ctx, value)
		case "action-reject":
			_, err = s.RejectGameAction(value)
		case "action-recover":
			_, err = s.recoverGameAction(ctx, value)
		}
		return err
	}
	return errors.New("不支持的主控操作")
}

// SurfaceReleased 职责：释放仅外窗持有的前台规划；使用：收起、隐藏或退出聊天卡片；边界：主窗仍在使用的会话不受影响。
func (g *ServiceGroup) SurfaceReleased() {
	g.mu.Lock()
	active := g.activeChat
	g.mu.Unlock()
	if active == "" {
		_ = g.coord.Activate("")
	}
}
