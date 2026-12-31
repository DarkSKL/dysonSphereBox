package agent

// 文件职责：向主控和悬浮视图提供同源审批、拒绝、回执查回与急停。
// 使用：只能操作后端已登记的原始意图。边界：不接收前端提交的新参数或目标进档，已发出的操作绝不重放。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	a "DysonSphereBox/agent/constant"
	"DysonSphereBox/agent/harness"
	model "DysonSphereBox/agent/model"
	"DysonSphereBox/agent/store"
	"DysonSphereBox/core"
	"DysonSphereBox/helper/gamebridge"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// GameActionDTO 职责：展示单次预演和真实回执；使用：聊天与宠物卡片；边界：不暴露内部授权令牌、所有者或完整能力目录。
type GameActionDTO struct {
	ID            string         `json:"id"`                // 游戏幂等操作号。
	SessionID     string         `json:"sessionId"`         // 发起的聊天会话。
	GameSessionID string         `json:"gameSessionId"`     // 原始游戏进档。
	GroupID       string         `json:"groupId"`           // 聊天轮次。
	Name          string         `json:"name"`              // 动作全名。
	Effect        string         `json:"effect"`            // 冻结契约中的副作用。
	Status        string         `json:"status"`            // 审批或执行状态。
	Message       string         `json:"message"`           // 可读说明。
	Arguments     map[string]any `json:"arguments"`         // 原参数。
	Preview       map[string]any `json:"preview,omitempty"` // 原预演结果。
	Receipt       map[string]any `json:"receipt,omitempty"` // 经身份核验的游戏回执。
	ExpiresAt     int64          `json:"expiresAt"`         // 审批期限。
	UpdatedAt     int64          `json:"updatedAt"`         // 最近状态变更时刻。
}

// actionDTO 职责：将持久化记录转换为展示值；使用：各视图共用；边界：数据库中的旧记录仅作历史展示。
func (*AgentService) actionDTO(row model.GameAction) GameActionDTO {
	var b actionBasis
	_ = json.Unmarshal(row.World, &b)
	dto := GameActionDTO{ID: row.ID, SessionID: row.ChatSessionID, GameSessionID: row.SessionID, GroupID: row.GroupID, Name: row.Name, Effect: b.Capability.Effect, Status: row.Status, Message: row.Message, ExpiresAt: row.ExpiresAt, UpdatedAt: row.UpdatedAt}
	_ = json.Unmarshal(row.Args, &dto.Arguments)
	_ = json.Unmarshal(row.Preview, &dto.Preview)
	if len(row.Receipt) != 0 {
		decoder := json.NewDecoder(bytes.NewReader(row.Receipt))
		decoder.UseNumber()
		_ = decoder.Decode(&dto.Receipt)
	}
	return dto
}

// emitAction 职责：通知两个视图和内存事件总线；使用：成功落盘或结算后；边界：玩家身份变化时不向新账号推送原内容。
func (s *AgentService) emitAction(row model.GameAction) {
	if owner, ok := s.gatewayUserID(); !ok || owner != row.Owner {
		return
	}
	s.mu.Lock()
	if row.Status == "proposed" {
		if s.proposals == nil {
			s.proposals = make(map[string]int64)
		}
		s.proposals[row.ID] = row.ExpiresAt
	} else {
		delete(s.proposals, row.ID)
	}
	s.mu.Unlock()
	s.publishHarness("game.action.updated", row.ID)
	s.surface("action", row.ChatSessionID, s.actionDTO(row))
	if ctx := core.GLOBAL.RuntimeContext; ctx != nil {
		runtime.EventsEmit(ctx, a.EventGameActionUpdated, s.actionDTO(row))
	}
}

// ListGameActions 职责：恢复当前玩家的审批和回执；使用：按聊天会话过滤，空值查询全部；边界：过期意图不可通过回读继续使用。
func (s *AgentService) ListGameActions(sessionID string) ([]GameActionDTO, error) {
	owner, ok := s.gatewayUserID()
	if !ok {
		return nil, errors.New("无法确认玩家身份")
	}
	if h := s.kernel.Load(); h != nil {
		s.revokeStaleProposals(h.rt)
	}
	rows, err := store.ListGameActions(owner, strings.TrimSpace(sessionID))
	if err != nil {
		return nil, err
	}
	out := make([]GameActionDTO, 0, len(rows))
	for _, row := range rows {
		out = append(out, s.actionDTO(row))
	}
	return out, nil
}

// ownedAction 职责：核实操作号与当前可信用户；使用：所有玩家主动入口；边界：不返回跨用户记录。
func (s *AgentService) ownedAction(id string) (model.GameAction, error) {
	owner, ok := s.gatewayUserID()
	if !ok || strings.TrimSpace(id) == "" {
		return model.GameAction{}, errors.New("玩家身份或操作号无效")
	}
	return store.LoadGameAction(owner, id)
}

// ApproveGameAction 职责：让原始审批单重新经过权限、Schema 和契约校验；使用：仅玩家界面确认；边界：不能把已经切到自动档的旧审批转成新动作。
func (s *AgentService) ApproveGameAction(id string) (GameActionDTO, error) {
	return s.approveGameAction(context.Background(), id)
}

// approveGameAction 职责：统一校验两个视图的原始审批；使用：外窗允许传入生命周期；边界：调用方无法传入替代契约或参数。
func (s *AgentService) approveGameAction(parent context.Context, id string) (GameActionDTO, error) {
	row, err := s.ownedAction(id)
	if err != nil {
		return GameActionDTO{}, err
	}
	rt, err := s.ensureHarness()
	if err != nil {
		return GameActionDTO{}, err
	}
	if err = s.refreshPolicy(rt); err != nil {
		return GameActionDTO{}, err
	}
	var b actionBasis
	if row.Status != "proposed" || json.Unmarshal(row.World, &b) != nil || row.ExpiresAt <= time.Now().UnixMilli() || !s.control.current(row.ControlID) || b.Stage != harness.Approval || !b.matches(s.gameManager().Snapshot()) || rt.Version() != b.Revision {
		if row.Status == "proposed" {
			_, _ = s.closeProposal(row, "revoked")
		}
		return GameActionDTO{}, errors.New("原审批单已失效或已处理")
	}
	ctx, cancel := context.WithTimeout(context.WithValue(parent, approvalKey{}, row), 20*time.Second)
	defer cancel()
	result := rt.Invoke(ctx, harness.InvokeRequest{UserID: row.Owner, SessionID: row.ChatSessionID, GroupID: row.GroupID, CapabilityName: row.Name, Arguments: json.RawMessage(row.Args), RegistryVersion: b.Revision})
	if result.Failure != nil {
		return GameActionDTO{}, errors.New(result.Failure.Error.Message)
	}
	if result.Err != nil {
		return GameActionDTO{}, result.Err
	}
	dto, ok := result.Value.(GameActionDTO)
	if !ok {
		return GameActionDTO{}, errors.New("动作未产生有效回执")
	}
	return dto, nil
}

// closeProposal 职责：按原记录关闭审批；使用：拒绝、急停或失效；边界：并发确认成功后不可覆写。
func (s *AgentService) closeProposal(row model.GameAction, status string) (GameActionDTO, error) {
	row.Status, row.UpdatedAt = status, time.Now().UnixMilli()
	if err := store.CloseProposal(row); err != nil {
		return GameActionDTO{}, err
	}
	s.emitAction(row)
	return s.actionDTO(row), nil
}

// RejectGameAction 职责：拒绝本人待审批动作；使用：任一玩家界面；边界：不访问游戏网络。
func (s *AgentService) RejectGameAction(id string) (GameActionDTO, error) {
	row, err := s.ownedAction(id)
	if err != nil {
		return GameActionDTO{}, err
	}
	return s.closeProposal(row, "rejected")
}

// EmergencyStopGame 职责：立即切换本地代次并取消所有在途动作；使用：玩家急停；边界：只撤销未提交审批，已发动作按原号恢复。
func (s *AgentService) EmergencyStopGame() error {
	s.control.stop()
	rows, err := store.ProposedActions()
	if err != nil {
		return err
	}
	for _, row := range rows {
		if !s.control.current(row.ControlID) {
			if _, closeErr := s.closeProposal(row, "revoked"); closeErr != nil {
				current, loadErr := store.LoadGameAction(row.Owner, row.ID)
				if loadErr != nil || current.Status == "proposed" {
					err = errors.Join(err, closeErr, loadErr)
				}
			}
		}
	}
	return err
}

// revokeStaleProposals 职责：使过期、已撤权或跨进档审批失效；使用：目录和会话变化时；边界：仅 CAS 关闭 proposed，数据库异常时确认入口仍会重新拦截。
func (s *AgentService) revokeStaleProposals(rt *harness.Runtime) {
	rows, err := store.ProposedActions()
	if err != nil || len(rows) == 0 {
		return
	}
	snapshot := s.gameManager().Snapshot()
	for _, row := range rows {
		var b actionBasis
		if !s.control.current(row.ControlID) || row.ExpiresAt <= time.Now().UnixMilli() || json.Unmarshal(row.World, &b) != nil || !b.matches(snapshot) || rt.Version() != b.Revision || !rt.Available(row.Name) {
			_, _ = s.closeProposal(row, "revoked")
		}
	}
}

// RecoverGameAction 职责：按原存档和操作号查回未决操作；使用：网络异常或异步结果缺失；边界：仅 opcode 5，不调用 Execute。
func (s *AgentService) RecoverGameAction(id string) (GameActionDTO, error) {
	return s.recoverGameAction(context.Background(), id)
}

// recoverGameAction 职责：按原身份查回；使用：两个视图共享；边界：只允许查回，不发起第二次写入。
func (s *AgentService) recoverGameAction(parent context.Context, id string) (GameActionDTO, error) {
	row, err := s.ownedAction(id)
	if err != nil {
		return GameActionDTO{}, err
	}
	switch row.Status {
	case "submitting", "pending", "unknown", "partial", "unverified":
	default:
		return GameActionDTO{}, errors.New("该操作无需查回")
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Second)
	defer cancel()
	manager := s.gameManager()
	before := manager.Snapshot()
	if row.Status == "partial" && (before.State != gamebridge.ConnectedIngame || before.Session.SessionID != row.SessionID) {
		return s.actionDTO(row), errors.New("请在原存档核对部分执行的回执")
	}
	result, err := manager.ActionResult(ctx, row.SessionID, row.ID)
	if err != nil {
		dto := s.actionDTO(row)
		var reply *gamebridge.ReplyError
		if errors.As(err, &reply) && reply.NoRecord() {
			dto.Message = "原操作号暂无记录，请保留原号核实，禁止重放"
			return dto, errors.New(dto.Message)
		}
		return dto, err
	}
	if err := ctx.Err(); err != nil {
		return s.actionDTO(row), err
	}
	// 原号查回结束后复核当前身份。断开、切档和切账号不得确认旧回执。
	if row.Status == "partial" {
		// ActionResult 唯一发包 opcode 5。这里只验调用来源及身份，原始状态与证据由台账核对。
		owner, ok := s.gatewayUserID()
		current := manager.Snapshot()
		if !ok || owner != row.Owner || current.State != gamebridge.ConnectedIngame || current.Session.SessionID != row.SessionID || before.ControlEpoch != current.ControlEpoch {
			return GameActionDTO{}, errors.New("玩家或存档已变化，保留原操作待核对")
		}
		raw, err := json.Marshal(result)
		if err != nil {
			return s.actionDTO(row), err
		}
		if err := ctx.Err(); err != nil {
			return s.actionDTO(row), err
		}
		confirmed, err := store.ConfirmPartialGameAction(row, raw)
		if err != nil {
			return s.actionDTO(row), err
		}
		s.emitAction(confirmed)
		return s.actionDTO(confirmed), nil
	}
	// 首次查到 partial 先固化原始事实，下一次显式核实才允许解除互斥。
	dto, err := s.settleGame(row.SessionID, row.ID, result, nil)
	if err == nil && dto.Status == "partial" {
		dto.Message += " 已发现部分执行，请再次按原号核实后再发起独立意图，禁止重放"
	}
	return dto, err
}

// settleGame 职责：让同步 ACK、查回和推送共用单向状态机；使用：写入后或收到原回执；边界：通信失败标为未知，不能把迟到回执当作重试依据。
func (s *AgentService) settleGame(session, id string, result map[string]any, callErr error) (GameActionDTO, error) {
	status, message := "unknown", "结果未知，请按原操作号查回"
	var raw []byte
	if callErr == nil {
		if result["sessionId"] != session || result["operationId"] != id {
			return GameActionDTO{}, errors.New("游戏回执不属于原动作")
		}
		status, _ = result["status"].(string)
		message, _ = result["message"].(string)
		raw, _ = json.Marshal(result)
	}
	row, changed, err := store.SettleGameAction(session, id, status, message, raw)
	if err != nil {
		return GameActionDTO{}, errors.Join(callErr, err)
	}
	if changed {
		s.emitAction(row)
	}
	return s.actionDTO(row), callErr
}

// handleGameEvent 职责：接收插件推送并更新原操作台账；使用：游戏桥监听协程；边界：不在 WebSocket 读协程上访问数据库。
func (s *AgentService) handleGameEvent(e gamebridge.BridgeEvent) {
	if e.Type == gamebridge.ActionCompleted {
		op, _ := e.Data["operationId"].(string)
		if gamebridge.ValidActionIdentity(e.SessionID, op) {
			_, _ = s.settleGame(e.SessionID, op, e.Data, nil)
		}
		return
	}
	if h := s.kernel.Load(); h != nil {
		s.revokeStaleProposals(h.rt)
	}
}
