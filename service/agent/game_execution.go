package agent

// 文件职责：编排主控游戏动作的预演、玩家审批、落盘与真实提交。
// 使用：只接受已通过内核校验的请求。边界：模型无法注入审批凭证，网络、数据库和回调均不持有服务状态锁。

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"DysonSphereBox/agent/harness"
	model "DysonSphereBox/agent/model"
	"DysonSphereBox/agent/store"
	"DysonSphereBox/helper/gamebridge"
)

// gameControl 职责：管理当前授权批次及在途动作；使用：发起和急停；边界：快速换代后在锁外取消。
type gameControl struct {
	mu     sync.Mutex
	token  string // 每次启动随机隔离，急停更换。
	id     uint64
	active map[uint64]context.CancelFunc
}

// begin 职责：将预演或提交加入当前批次；使用：调用开始；边界：完成回收不影响其他请求。
func (g *gameControl) begin(parent context.Context) (context.Context, string, func()) {
	ctx, cancel := context.WithCancel(parent)
	token := rand.Text()
	g.mu.Lock()
	if g.token == "" {
		g.token = token
	}
	if g.active == nil {
		g.active = map[uint64]context.CancelFunc{}
	}
	g.id++
	id, token := g.id, g.token
	g.active[id] = cancel
	g.mu.Unlock()
	return ctx, token, func() { g.mu.Lock(); delete(g.active, id); g.mu.Unlock(); cancel() }
}

// stop 职责：立即作废原批次；使用：急停、退出；边界：已提交操作仍按原身份查回。
func (g *gameControl) stop() {
	token := rand.Text()
	g.mu.Lock()
	old := g.active
	g.active = nil
	g.token = token
	g.mu.Unlock()
	for _, cancel := range old {
		cancel()
	}
}

// current 职责：判断急停代次；使用：落盘前后核验；边界：空值不代表有效授权。
func (g *gameControl) current(token string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return token != "" && g.token == token
}

// actionBasis 职责：冻结原审批物理依据；使用：玩家确认时交叉复核；边界：不保存会随连接改变的 opcode。
type actionBasis struct {
	Capability gamebridge.Capability       `json:"capability"`
	Session    gamebridge.SessionState     `json:"session"`
	Epoch      uint64                      `json:"controlEpoch"`
	Revision   uint64                      `json:"registryVersion"`
	Stage      harness.GamePermissionStage `json:"stage"`
}

// approvalKey 职责：只允许后端确认入口携带已核验意图；使用：穿过同一内核复核；边界：无对应 JSON 参数。
type approvalKey struct{}

// matches 职责：验证存档身份、时钟和位置；使用：预演后、审批和真实提交前；边界：暂停、联机或换代一律失效。
func (b actionBasis) matches(s gamebridge.BridgeSnapshot) bool {
	before, e1 := strconv.ParseInt(b.Session.Tick, 10, 64)
	now, e2 := strconv.ParseInt(s.Session.Tick, 10, 64)
	a, z := b.Session.PlanetID, s.Session.PlanetID
	return e1 == nil && e2 == nil && now >= before && b.Epoch == s.ControlEpoch && s.State == gamebridge.ConnectedIngame && s.Session.Phase == "running" && s.Session.Mode == "single" && s.Session.SessionID == b.Session.SessionID && s.Session.SaveRef == b.Session.SaveRef && (a == nil && z == nil || a != nil && z != nil && *a == *z)
}

// validateIntent 职责：复核可信身份、开关和冻结依据；使用：实际授权前与意图提交后；边界：不能仅凭模型提供的名称、档位或进档授权。
func (s *AgentService) validateIntent(ctx context.Context, a model.GameAction, b actionBasis) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	h := s.kernel.Load()
	owner, ok := s.gatewayUserID()
	if !ok || owner != a.Owner || !s.gatewaySessionValid(a.ChatSessionID) || s.configBusy.Load() || !s.control.current(a.ControlID) || h == nil || h.rt.Version() != b.Revision || !h.rt.Available(a.Name) || !b.matches(s.gameManager().Snapshot()) {
		return errors.New("账号、授权、游戏状态或控制代次已变化，请重新预演")
	}
	return nil
}

// invokeGameAction 职责：按照内核档位选择预演审批或自动提交；使用：游戏插件唯一动作回调；边界：玩家审批只接受私有上下文，原号不复用。
// 逻辑流：冻结身份和目录，按档位登记预案或核验审批，再通过管理器预检、同步落盘和提交。
func (s *AgentService) invokeGameAction(parent context.Context, q harness.InvokeRequest, c gamebridge.Capability, args map[string]any) (any, error) {
	if q.Stage == harness.Readonly || !q.Stage.Valid() {
		return nil, errors.New("当前为只读模式")
	}
	ctx, token, finish := s.control.begin(parent)
	defer finish()
	snap := s.gameManager().Snapshot()
	// 审批回读必须解码到零值。复用当前契约会让 JSON 解码器改写共享的标签和 Schema 底层数组，
	// 并让旧审批中缺失的字段错误继承当前契约的授权。
	var basis actionBasis
	a, approved := ctx.Value(approvalKey{}).(model.GameAction)
	if approved {
		if q.Stage != harness.Approval || a.Status != "proposed" || a.ControlID != token || a.Owner != q.UserID || a.ChatSessionID != q.SessionID || a.Name != c.Name || a.ExpiresAt <= time.Now().UnixMilli() || json.Unmarshal(a.World, &basis) != nil || basis.Stage != q.Stage || !basis.Capability.SameContract(c) || basis.Session.SessionID != a.SessionID || string(a.Args) != string(q.Arguments) {
			return nil, errors.New("审批身份或能力契约已失效")
		}
	} else {
		basis = actionBasis{Capability: c, Session: snap.Session, Epoch: snap.ControlEpoch, Revision: q.RegistryVersion, Stage: q.Stage}
		id := rand.Text()
		if q.CallID != "" {
			data, _ := json.Marshal([]string{q.UserID, q.SessionID, q.GroupID, q.CallID})
			id = fmt.Sprintf("op_%x", sha256.Sum256(data))
		}
		world, err := json.Marshal(basis)
		if err != nil {
			return nil, err
		}
		now := time.Now().UnixMilli()
		a = model.GameAction{ID: id, Owner: q.UserID, ChatSessionID: q.SessionID, GroupID: q.GroupID, SessionID: snap.Session.SessionID, ControlID: token, Name: c.Name, Args: []byte(q.Arguments), World: world, CreatedAt: now, UpdatedAt: now}
	}
	if err := s.validateIntent(ctx, a, basis); err != nil {
		return nil, err
	}
	if q.Stage == harness.Approval && !approved {
		preview, err := s.gameManager().Preview(ctx, c.Name, args, c)
		if err != nil {
			return nil, err
		}
		if preview.Data["executable"] != true {
			return map[string]any{"status": "preview_rejected", "preview": preview.Data}, nil
		}
		if preview.SessionID != a.SessionID || preview.ControlEpoch != basis.Epoch {
			return nil, errors.New("预演期间进档已变化")
		}
		if err = s.validateIntent(ctx, a, basis); err != nil {
			return nil, err
		}
		a.Preview, err = json.Marshal(preview.Data)
		if err != nil {
			return nil, err
		}
		a.Status, a.ExpiresAt = "proposed", time.Now().Add(5*time.Minute).UnixMilli()
		if err = store.CreateGameAction(a); err != nil {
			return nil, err
		}
		if err = s.validateIntent(ctx, a, basis); err != nil {
			_, _ = s.closeProposal(a, "revoked")
			return nil, err
		}
		s.emitAction(a)
		return map[string]any{"status": "approval_required", "operationId": a.ID, "message": "等待玩家确认，尚未执行"}, nil
	}
	dto, err := s.executeIntent(ctx, a, basis, args, approved)
	var rejected *gamebridge.PreviewRejection
	if !approved && errors.As(err, &rejected) {
		return map[string]any{"status": "preview_rejected", "preview": rejected.Data}, nil
	}
	return dto, err
}

// executeIntent 职责：经管理器写锁提交，持久化后按原身份结算；使用：审批确认与自动档；边界：失败不换号重试，第三方标签不能伪造防御授权。
func (s *AgentService) executeIntent(ctx context.Context, a model.GameAction, b actionBasis, args map[string]any, approved bool) (GameActionDTO, error) {
	persisted := false
	allowed := (b.Capability.Provider == "game" || b.Capability.Provider == "assist") && b.Capability.AllowDuringThreat
	opts := gamebridge.ExecuteOptions{Expected: &b.Capability, ControlEpoch: b.Epoch, AllowDuringThreat: allowed}
	manager := s.gameManager()
	// 先订阅再提交，覆盖推送先于 ACK 的窗口。审批入口由既有台账事件异步刷新。
	var events <-chan gamebridge.BridgeEvent
	if !approved {
		ch, unsubscribe := manager.Subscribe(gamebridge.ActionCompleted, gamebridge.Disconnected, gamebridge.SessionChanged, gamebridge.CatalogChanged, gamebridge.ThreatPreempted)
		defer unsubscribe()
		events = ch
	}
	result, err := manager.Execute(ctx, a.Name, a.SessionID, a.ID, args, func(preview gamebridge.PreviewResult) error {
		if preview.ControlEpoch != b.Epoch || preview.SessionID != a.SessionID || !preview.Capability.SameContract(b.Capability) {
			return errors.New("预检契约不一致")
		}
		if err := s.validateIntent(ctx, a, b); err != nil {
			return err
		}
		if !approved {
			var err error
			a.Preview, err = json.Marshal(preview.Data)
			if err != nil {
				return err
			}
		}
		a.Status, a.UpdatedAt = "submitting", time.Now().UnixMilli()
		if err := store.SubmitGameAction(a, approved); err != nil {
			return err
		}
		persisted = true
		s.emitAction(a)
		return s.validateIntent(ctx, a, b)
	}, opts)
	if !persisted {
		// 只有预演、原子登记前的拒绝可以确认未提交。真实发送后即使连接失败也只能结算原号。
		if !approved && err != nil {
			return GameActionDTO{}, &notSubmitted{err}
		}
		return GameActionDTO{}, err
	}
	dto, err := s.settleGame(a.SessionID, a.ID, result, err)
	if events == nil || err != nil || result["status"] != "pending" || dto.Status != "pending" {
		return dto, err
	}
	// Execute 已释放写锁。先核验结算后的台账与控制代次，再等原号，绝不发包。
	if s.validateIntent(ctx, a, b) != nil {
		return dto, nil
	}
	wait, cancel := context.WithTimeout(ctx, 130*time.Second)
	defer cancel()
	if receipt := awaitGameReceipt(wait, events, a.SessionID, a.ID, b.Epoch, allowed); receipt != nil {
		return s.settleGame(a.SessionID, a.ID, receipt, nil)
	}
	return dto, nil
}

// awaitGameReceipt 仅消费同一代的已验证推送。退订、超时、急停等均保留原 pending。
func awaitGameReceipt(ctx context.Context, events <-chan gamebridge.BridgeEvent, session, operation string, epoch uint64, allowThreat bool) map[string]any {
	for ctx.Err() == nil {
		select {
		case <-ctx.Done():
			return nil
		case event, ok := <-events:
			if !ok || event.Type == gamebridge.Disconnected || event.ControlEpoch != epoch || event.Type == gamebridge.ThreatPreempted && !allowThreat {
				return nil
			}
			if event.Type == gamebridge.ActionCompleted && event.SessionID == session && event.Data["sessionId"] == session && event.Data["operationId"] == operation && event.Data["status"] != "pending" {
				return event.Data
			}
		}
	}
	return nil
}

// notSubmitted 由提交路径根据落盘事实构造，不能由提供方文本声明。
type notSubmitted struct{ error }

func (e *notSubmitted) Unwrap() error { return e.error }
