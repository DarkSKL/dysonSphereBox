package agent

// 文件职责：绑定单轮工作区、复核身份和投递已结算批次。使用：前台会话循环。
// 边界：不持锁调用插件，不产生额外的模型及游戏请求。

import (
	"DysonSphereBox/agent/harness"
	"DysonSphereBox/agent/llm"
	agentRuntime "DysonSphereBox/agent/runtime"
	"DysonSphereBox/core"
	"context"
	"errors"
	"fmt"
	"slices"
)

// contextTurn 职责：持有独立请求代次；使用：本次串行模型循环；边界：不复用插件实例。
type contextTurn struct {
	evidenceIndex                 int                   // 宿主注入位置，零为无额外检索。
	proofs                        map[string]queryProof // 仅当前会话组的真实单项查询。
	owner                         *AgentService
	usage                         harness.ContextBatch // 本轮实际计量。
	directory                     *turnProjection      // 仅复用同会话、同版本、同可见目录。
	rt                            *harness.Runtime
	state                         *sessionState
	scope                         harness.ContextScope
	provider                      string // 运行渠道，账号通道需要回放思考块。
	revision                      harness.ContextRevision
	refs                          []string
	replay                        map[string]bool         // 仅本请求组已持久化的回执。
	prior                         harness.ContextRevision // 回执所属版本。
	enhanced, suspended, retrying bool
}

// contextView 职责：提供当前授权目录；使用：设置和管理入口；边界：未初始化或配置不可用返回空。
func (s *AgentService) contextView(id string) harness.View {
	h := s.kernel.Load()
	if h == nil || s.refreshPolicy(h.rt) != nil {
		return harness.View{}
	}
	return h.rt.ViewFor(id)
}

// capture 职责：记录无需额外查询的运行基准；使用：准备及发送前；边界：未知位置不填默认星球。
func (t *contextTurn) capture(version uint64) harness.ContextRevision {
	s := t.owner
	return s.contextRevision(t.scope.SessionID, version)
}

// contextRevision 职责：复核目录、游戏及计划；使用：管理与校验；边界：未知身份不跨范围复用。
func (s *AgentService) contextRevision(id string, version uint64) harness.ContextRevision {
	snap := s.gameManager().Snapshot()
	rev := harness.ContextRevision{Registry: version, Policy: s.permissionVersion.Load(), Config: core.ConfigRevision(), Mount: version, ControlEpoch: snap.ControlEpoch, Catalog: uint64(snap.CatalogRevision), GameSessionID: snap.Session.SessionID, SaveID: snap.Session.SaveRef}
	if host := s.kernel.Load(); host != nil {
		rev.Mount = host.rt.ContextEpoch()
	}
	if p := snap.Session.PlanetID; p != nil {
		rev.Location = fmt.Sprint(*p)
	}
	if board, err := s.coord.Snapshot(id); err == nil {
		rev.PlanEpoch = board.PlanEpoch
	}
	return rev
}

// validContextScope 职责：验证会话和请求版本；使用：发包、工具执行及结算；边界：授权失效不重播。
func (s *AgentService) validContextScope(scope harness.ContextScope) bool {
	user, ok := s.gatewayUserID()
	if !ok || user != scope.UserID || scope.Role != "fast" || scope.InstanceID != "fast" || scope.GroupID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.sessions[scope.SessionID]
	return !s.closed && (s.activeChat == "" || s.activeChat == scope.SessionID) && state != nil && state.generation == scope.Generation && state.activeGroupID == scope.GroupID
}

// current 职责：检查代次；使用：前台发包；边界：不代替执行时校验。
func (t *contextTurn) current() bool {
	s := t.owner
	user, ok := s.gatewayUserID()
	if !ok || user != t.scope.UserID || s.configBusy.Load() || t.rt.Version() != t.revision.Registry {
		return false
	}
	s.mu.Lock()
	valid := !s.closed && (s.activeChat == "" || s.activeChat == t.scope.SessionID) && s.sessions[t.scope.SessionID] == t.state && t.state.generation == t.scope.Generation && t.state.activeGroupID == t.scope.GroupID
	s.mu.Unlock()
	return valid && t.revision == t.capture(t.rt.Version())
}

// validate 职责：计算续轮协议补齐后的历史硬限；使用：网络前最后一关；边界：未知窗口只执行既有字符限制。
func (t *contextTurn) validate(ctx context.Context, history []llm.Message, tools []llm.ToolDef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !t.enhanced && !t.retrying {
		return nil
	}
	if err := t.owner.refreshPolicy(t.rt); err != nil {
		return err
	}
	if t.retrying {
		if !t.current() {
			return errors.New("stale_view：重建期间授权或会话再次变化")
		}
	} else if !t.current() {
		return t.refreshOrStop()
	}
	if len(t.refs) > 0 && !t.rt.ValidReferences(ctx, t.scope, t.revision, t.refs) {
		return t.refreshOrStop()
	}
	size := 0
	for _, m := range history {
		if m.Role == "system" {
			continue
		}
		b := historyBlock{messages: []llm.Message{m}}
		size += b.measure() + len([]rune(m.ReasoningContent))
		if size > 100000 {
			return errors.New("protected_overflow：必要信息超出历史上限，请缩小目标")
		}
	}
	return ctx.Err()
}

// refreshOrStop 职责：过代只重建一次；使用：发送前；边界：切号和失效会话不可回退。
func (t *contextTurn) refreshOrStop() error {
	t.suspended = true
	if t.retrying || !t.owner.validContextScope(t.scope) {
		return errors.New("stale_view：会话或身份已失效")
	}
	t.retrying = true
	return agentRuntime.ErrRefreshProjection
}

// settle 职责：仅提交完整有序结果；使用：落盘消息或批次后；边界：不给观察者原始正文。
func (t *contextTurn) settle(ctx context.Context, round int, results []harness.ContextResult, terminal bool) {
	if !t.enhanced || ctx.Err() != nil || !t.current() {
		return
	}
	b := t.usage
	b.Version, b.Scope, b.Revision, b.Round, b.Results, b.Terminal = 1, t.scope, t.revision, round, slices.Clone(results), terminal
	t.rt.ObserveSettled(b)
}

// boundInvocation 职责：绑定当轮内核请求；使用：前台分派；边界：旧配置不可调用记忆。
func (t *contextTurn) boundInvocation(round int, id string) harness.InvokeRequest {
	q := harness.InvokeRequest{SessionID: t.scope.SessionID, GroupID: t.scope.GroupID, UserID: t.scope.UserID, CallID: id, RegistryVersion: t.revision.Registry}
	if t.enhanced {
		q.Scope, q.Revision, q.Round = t.scope, t.revision, round
	}
	return q
}
