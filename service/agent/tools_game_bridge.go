package agent

import (
	agentMCP "DysonSphereBox/helper/agent/mcp"
	"DysonSphereBox/helper/agent/store"
	"DysonSphereBox/helper/agent/toolkit"
	"DysonSphereBox/helper/gamebridge"
	agentModel "DysonSphereBox/model/agent"
	"DysonSphereBox/service/system"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"
)

// gameToolArgs 是游戏桥 MCP 参数，插件负责验证具体能力的 args。
type gameToolArgs struct {
	Name        string         `json:"name"`
	Args        map[string]any `json:"args"`
	SessionID   string         `json:"sessionId"`
	OperationID string         `json:"operationId"`
	Search      string         `json:"search"`
	Offset      int            `json:"offset"`
}

// toolBrowseGameTools 转发游戏目录浏览请求。
func (s *AgentService) toolBrowseGameTools(ctx context.Context, raw json.RawMessage) (any, error) {
	var a gameToolArgs
	if err := toolkit.Decode(raw, &a); err != nil {
		return nil, err
	}
	return (&system.GameBridgeOperations{}).BrowseGameTools(ctx, a.Search, a.Offset)
}

// toolQueryGame 转发只读查询。
func (s *AgentService) toolQueryGame(ctx context.Context, raw json.RawMessage) (any, error) {
	var a gameToolArgs
	if err := toolkit.Decode(raw, &a); err != nil {
		return nil, err
	}
	if session, delegated := s.delegatedGameSession(ctx); delegated {
		if session == "" {
			return nil, errors.New("专业角色会话已失效")
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		return gamebridge.CallObserved(callCtx, a.Name, "query", session, a.Args)
	}
	return (&system.GameBridgeOperations{}).QueryGame(ctx, a.Name, a.Args)
}

// toolPreviewGame 转发动作预览。
func (s *AgentService) toolPreviewGame(ctx context.Context, raw json.RawMessage) (any, error) {
	var a gameToolArgs
	if err := toolkit.Decode(raw, &a); err != nil {
		return nil, err
	}
	if session, delegated := s.delegatedGameSession(ctx); delegated {
		if session == "" {
			return nil, errors.New("专业角色会话已失效")
		}
		callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		result, err := gamebridge.CallObserved(callCtx, a.Name, "preview", session, a.Args)
		if err != nil {
			return nil, err
		}
		id := agentMCP.AgentSessionIDFromContext(ctx)
		s.mu.Lock()
		run := s.delegatedRuns[id]
		s.mu.Unlock()
		if run != nil && run.specialist != nil && run.specialist.propose != nil {
			proposal, err := run.specialist.propose(ctx, a.Name, a.Args, result)
			if err != nil {
				return nil, err
			}
			if proposal != "" {
				result["approvalId"] = proposal
			}
		}
		return result, nil
	}
	return (&system.GameBridgeOperations{}).PreviewGame(ctx, a.Name, a.Args)
}

// toolExecuteGame 转发已授权的动作提交。
func (s *AgentService) toolExecuteGame(ctx context.Context, raw json.RawMessage) (any, error) {
	var a gameToolArgs
	if err := toolkit.Decode(raw, &a); err != nil {
		return nil, err
	}
	release, err := gamebridge.AcquireMutation()
	if err != nil {
		return nil, err
	}
	defer release()
	if s.gameControl != nil {
		s.gameControl.mu.Lock()
		paused := s.gameControl.world.SessionID == a.SessionID && (s.gameControl.controlMode == "defense" || (s.gameControl.controlMode == "review" && s.gameControl.goal.NeedsReview))
		s.gameControl.mu.Unlock()
		if paused {
			return nil, errors.New("当前进档处于防御或现场核对模式，普通游戏动作已冻结")
		}
	}
	if pending, err := store.HasUnresolvedGameAction(a.SessionID); err != nil || pending {
		return nil, errors.New("存在未核对的游戏动作，请先通过游戏助手查询回执")
	}
	owner, valid := gameOwnerIdentity()
	if !valid || !gamebridge.ValidActionIdentity(a.SessionID, a.OperationID) {
		return nil, errors.New("无法确认动作身份")
	}
	if _, err := store.LoadGameAction(owner, a.OperationID); err == nil {
		return nil, errors.New("操作编号已登记，请查询原操作回执")
	}
	args, err := json.Marshal(a.Args)
	if err != nil {
		return nil, err
	}
	now := time.Now().UnixMilli()
	record := agentModel.GameAction{ID: a.OperationID, Owner: owner, SessionID: a.SessionID, Role: "tool_assistant", Name: a.Name, Status: "submitting", Args: args, CreatedAt: now, UpdatedAt: now}
	callCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	tracker := &gamebridge.ThreatTracker{}
	sent := false
	result, callErr := gamebridge.SubmitObserved(callCtx, a.Name, a.SessionID, a.OperationID, a.Args, gamebridge.WorldObservation{SessionID: a.SessionID}, func(data map[string]any) error {
		if s.gameControl != nil {
			s.gameControl.mu.Lock()
			defer s.gameControl.mu.Unlock()
			active, err := s.gameControl.threat.Observe(a.SessionID, data)
			if active {
				if s.gameControl.world.SessionID == a.SessionID {
					s.gameControl.controlMode, s.gameControl.controlMessage = "defense", "黑雾威胁已触发，冻结普通动作"
					s.gameControl.controlID = ""
				}
				return errors.New("黑雾威胁已触发，冻结普通动作")
			}
			return err
		}
		active, err := tracker.Observe(a.SessionID, data)
		if active {
			return errors.New("黑雾威胁已触发，停止普通动作")
		}
		return err
	}, func(send func() error) error {
		if s.gameControl != nil {
			s.gameControl.mu.Lock()
			defer s.gameControl.mu.Unlock()
			if s.gameControl.world.SessionID == a.SessionID && (s.gameControl.controlMode == "defense" || (s.gameControl.controlMode == "review" && s.gameControl.goal.NeedsReview)) {
				return errors.New("当前处于防御或现场核对模式")
			}
		}
		if decision := s.authorizeToolCall(ctx, "execute_game_action", raw); !decision.Allowed {
			return errors.New("动作权限已变化")
		}
		if err := store.CreateGameAction(record); err != nil {
			return errors.New("操作编号已登记或无法持久化，请查询原操作回执")
		}
		sent = true
		return send()
	})
	if s.gameControl != nil {
		defer s.gameControl.emitUpdated()
		defer s.gameControl.maybeStartDefenseCheck()
	}
	if !sent {
		return nil, callErr
	}
	return map[string]any{"sessionId": a.SessionID, "operationId": a.OperationID, "data": result}, s.settleGameAction(record, result, callErr)
}

// toolGameActionResult 转发原操作回执查询。
func (s *AgentService) toolGameActionResult(ctx context.Context, raw json.RawMessage) (any, error) {
	var a gameToolArgs
	if err := toolkit.Decode(raw, &a); err != nil {
		return nil, err
	}
	owner, valid := gameOwnerIdentity()
	if !valid {
		return nil, errors.New("无法确认动作身份")
	}
	record, err := store.LoadGameAction(owner, a.OperationID)
	if err != nil || record.SessionID != a.SessionID || !slices.Contains([]string{"submitting", "pending", "unknown", "unverified", "partial"}, record.Status) {
		return (&system.GameBridgeOperations{}).GameActionResult(ctx, a.SessionID, a.OperationID)
	}
	release, err := gamebridge.AcquireMutation()
	if err != nil {
		return nil, err
	}
	defer release()
	result, callErr := (&system.GameBridgeOperations{}).GameActionResult(ctx, a.SessionID, a.OperationID)
	receipt, _ := result.(map[string]any)
	return result, s.settleGameAction(record, receipt, callErr)
}

// delegatedGameSession 职责：读取专业角色可信进档标识；使用：现有游戏桥 Handler；边界：普通直聊保留既有调用路径。
func (s *AgentService) delegatedGameSession(ctx context.Context) (string, bool) {
	id := agentMCP.AgentSessionIDFromContext(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	run := s.delegatedRuns[id]
	if run != nil && run.specialist != nil {
		return run.specialist.sessionID, true
	}
	return "", delegatedSessionID(id)
}
