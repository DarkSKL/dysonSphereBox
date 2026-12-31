package gamebridge

// 文件职责：按冻结的能力契约执行只读查询、预演和回执查回。
// 使用：常驻管理器按请求类型调用。边界：不接受任意 opcode，不从通用入口执行写入。

import (
	"context"
	"errors"
)

// PreviewResult 职责：绑定预演依据；使用：审批记录与提交前契约比较；边界：预演成功不代表玩家已授权。
type PreviewResult struct {
	// SessionID 职责：绑定预演进档，审批时禁止跨档复用。
	SessionID string `json:"sessionId"`
	// ControlEpoch 职责：记录控制代次，提交前变化即失效。
	ControlEpoch uint64 `json:"controlEpoch"`
	// Capability 职责：冻结当前动作契约，审批前用 SameContract 核验。
	Capability Capability `json:"capability"`
	// Data 职责：保存插件预演回包，不能作为执行回执。
	Data map[string]any `json:"data"`
}

// Query 职责：按当前目录直通查询；使用：进程内只读插件；边界：仅需要会话时附加进档标识。
func (m *Manager) Query(ctx context.Context, name string, args map[string]any, expected ...Capability) (map[string]any, error) {
	v, err := m.view()
	if err != nil {
		return nil, err
	}
	result, err := v.invoke(ctx, name, "query", args, expected)
	return result.Data, err
}

// Preview 职责：执行一次真实预演；使用：生成待审批或自动执行前的依据；边界：不发送 operationId。
func (m *Manager) Preview(ctx context.Context, name string, args map[string]any, expected ...Capability) (PreviewResult, error) {
	v, err := m.view()
	if err != nil {
		return PreviewResult{}, err
	}
	return v.invoke(ctx, name, "preview", args, expected)
}

// ActionResult 职责：在常驻连接按原身份查回；使用：异步结果、断线恢复；边界：只发送 opcode 5。
func (m *Manager) ActionResult(ctx context.Context, sessionID, operationID string) (map[string]any, error) {
	v, err := m.view()
	if err != nil {
		return nil, err
	}
	return v.result(ctx, sessionID, operationID)
}

// result 职责：核对查回请求与应答的身份；使用：原动作结果恢复；边界：不匹配时回执仍为未知。
func (v bridgeView) result(ctx context.Context, sessionID, operationID string) (map[string]any, error) {
	if !ValidActionIdentity(sessionID, operationID) {
		return nil, errors.New("会话或操作编号无效")
	}
	data, err := v.wire.request(ctx, 5, map[string]any{"sessionId": sessionID, "operationId": operationID}, nil)
	return verifyReceipt(data, err, sessionID, operationID)
}

// state 职责：主动获取权威进档状态；使用：严格观测与写前复核；边界：常驻连接由读协程按原始顺序更新缓存。
func (v bridgeView) state(ctx context.Context) (SessionState, error) {
	data, err := v.wire.request(ctx, 3, map[string]any{}, nil)
	if err != nil {
		return SessionState{}, err
	}
	return decodeWorldSession(data)
}

// invoke 职责：按名称、类型、权限和会话约束组包；使用：读取或预演；边界：只读 API 即使传入动作名也无法调度执行。
func (v bridgeView) invoke(ctx context.Context, name, phase string, args map[string]any, expected []Capability) (PreviewResult, error) {
	var result PreviewResult
	kind := "query"
	if phase == "preview" {
		kind = "action"
	} else if phase != "query" {
		return result, errors.New("不支持的只读调用类型")
	}
	b, err := v.directory.lookup(name, kind)
	if err != nil {
		return result, err
	}
	if len(expected) > 1 || len(expected) == 1 && !b.capability.SameContract(expected[0]) {
		return result, errors.New("游戏能力契约已变化")
	}
	if args == nil {
		args = map[string]any{}
	}
	data := map[string]any{"args": args}
	if b.capability.RequiresSession || kind == "action" {
		sessionID := v.session.SessionID
		if !cursorID.MatchString(sessionID) {
			return result, errors.New("游戏会话未就绪")
		}
		data["sessionId"] = sessionID
		result.SessionID = sessionID
	}
	if kind == "action" {
		if v.session.Phase != "running" || v.session.Mode != "single" {
			return result, errors.New("预演仅允许在运行中的单机进档执行")
		}
		data["phase"] = phase
	}
	payload, err := v.wire.request(ctx, b.opcode, data, v.guard)
	if err != nil {
		return PreviewResult{}, err
	}
	m := v.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	if !v.validLocked() || (kind == "action" && v.epoch != m.snapshot.ControlEpoch) {
		return PreviewResult{}, errors.New("请求期间游戏状态或契约已变化")
	}
	result.ControlEpoch = v.epoch
	if kind == "action" {
		result.Capability = b.capability.clone()
	}
	result.Data = payload
	return result, nil
}
