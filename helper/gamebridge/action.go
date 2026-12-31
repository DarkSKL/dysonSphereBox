package gamebridge

// 文件职责：在一个控制代次和同一连接内仲裁游戏写入。
// 使用：调用方核实授权并持久化意图，管理器复核物理前提。边界：不暴露绕过预演或回执身份校验的写入口。

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync/atomic"
)

// mutationLock 职责：以非阻塞凭证串行化盒子内所有游戏写入；使用：进程内所有控制入口；边界：插件外部的玩家操作仍由预检核对。
var mutationLock atomic.Pointer[byte]

// AcquireMutation 职责：获取独占游戏写入资源（机甲、库存及设施）；使用：动作提交和查回；边界：忙时拒绝，不排队旧指令。
func AcquireMutation() (func(), error) {
	lease := new(byte)
	if !mutationLock.CompareAndSwap(nil, lease) {
		return nil, errors.New("游戏控制权正在被其他动作使用")
	}
	return func() { mutationLock.CompareAndSwap(lease, nil) }, nil
}

// ValidActionIdentity 职责：检查插件接受的会话与操作编号范围；使用：持久化意图前；边界：仅检查格式，不证明进档当前有效。
func ValidActionIdentity(session, operation string) bool {
	return cursorID.MatchString(session) && cursorID.MatchString(operation)
}

// ExecuteOptions 职责：接收上层针对本次动作的敌情策略；使用：仅由已授权的调用方传入；边界：不来自模型参数，不覆盖进档、单机及控制代次校验。
type ExecuteOptions struct {
	// AllowDuringThreat 职责：允许在已确认的敌情期间执行；使用：上层已批准的防御等动作；边界：零值冻结，观测异常仍阻断。
	AllowDuringThreat bool
	// Expected 职责：绑定反射契约；使用：注册表派发动作时提供；边界：提交前出现不匹配即拒绝。
	Expected *Capability
	// ControlEpoch 职责：冻结调用前控制代次；使用：非零时要求完全匹配；边界：不能继承旧进档授权。
	ControlEpoch uint64
}

// actionGate 职责：传递单次授权与落盘回调；使用：执行前复核；边界：不可放宽物理约束。
type actionGate struct {
	options   ExecuteOptions
	preSubmit func(PreviewResult) error
}

// authorize 职责：执行协商后的遥测底线；使用：预演后和真实发包之前；边界：旧桥不发补读请求，内置防御许可也不豁免不完整读数。
func (g actionGate) authorize(s BridgeSnapshot) error {
	if !s.TelemetrySupported {
		return nil
	}
	if s.Threat == nil || s.Threat.SessionID != s.Session.SessionID {
		return errors.New("尚未收到当前进档的敌情基线")
	}
	if s.Threat.Incomplete {
		return errors.New("敌情观测不完整，暂停执行")
	}
	if s.Threat.Active && !g.options.AllowDuringThreat {
		return errors.New("黑雾敌情未解除，普通动作冻结")
	}
	return nil
}

// Execute 职责：独占提交已获上层许可的动作；使用：preSubmit 核对最新预演、权限与原审批并同步落盘；边界：可省略单个策略选项，回调报错或控制代次变更时不发送。
// 逻辑流：取得写锁，冻结契约和参数，检查状态、预演和敌情，落盘后在实际写出前复核，按原身份接收回执。
func (m *Manager) Execute(ctx context.Context, name, sessionID, operationID string, args map[string]any, preSubmit func(PreviewResult) error, options ...ExecuteOptions) (map[string]any, error) {
	if preSubmit == nil || !ValidActionIdentity(sessionID, operationID) {
		return nil, errors.New("缺少意图落盘回调或动作身份无效")
	}
	gate := actionGate{preSubmit: preSubmit}
	if len(options) > 1 {
		return nil, errors.New("每次动作只能指定一份执行策略")
	}
	if len(options) == 1 {
		gate.options = options[0]
	}
	release, err := AcquireMutation()
	if err != nil {
		return nil, err
	}
	defer release()
	v, err := m.view()
	if err != nil {
		return nil, err
	}
	b, err := v.directory.lookup(name, "action")
	if err != nil {
		return nil, err
	}
	if gate.options.Expected != nil && !gate.options.Expected.SameContract(b.capability) || gate.options.ControlEpoch != 0 && gate.options.ControlEpoch != v.epoch {
		return nil, errors.New("游戏动作契约或控制代次已变化")
	}
	c := b.capability
	if c.ProviderID() == "" || sessionID != v.session.SessionID {
		return nil, errors.New("进档或能力契约已变化，请重新预演")
	}
	gate.options.AllowDuringThreat = gate.options.AllowDuringThreat && c.AllowDuringThreat && (c.Provider == "game" || c.Provider == "assist")
	return v.execute(ctx, b, operationID, args, gate)
}

// execute 职责：冻结参数，核对物理前提并持久化意图；使用：仅持有全局写凭证的入口；边界：不调用业务观测能力。
func (v bridgeView) execute(ctx context.Context, action binding, operation string, args map[string]any, gate actionGate) (map[string]any, error) {
	session := v.session.SessionID
	if args == nil {
		args = map[string]any{}
	}
	frozen, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	if _, err = v.checkActionState(ctx); err != nil {
		return nil, err
	}
	preview, err := v.wire.request(ctx, action.opcode, map[string]any{"sessionId": session, "phase": "preview", "args": json.RawMessage(frozen)}, v.guard)
	if err != nil {
		return nil, err
	}
	if preview["executable"] != true {
		return nil, &PreviewRejection{Data: preview}
	}
	status, err := v.checkActionState(ctx)
	if err != nil {
		return nil, err
	}
	if err = gate.authorize(status); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if gate.preSubmit != nil {
		if err = gate.preSubmit(PreviewResult{SessionID: session, ControlEpoch: v.epoch, Capability: action.capability.clone(), Data: preview}); err != nil {
			return nil, err
		}
	}
	guard := func(send func() error) error {
		return v.commit(gate, send)
	}
	result, err := v.wire.request(ctx, action.opcode, map[string]any{"sessionId": session, "operationId": operation, "phase": "execute", "args": json.RawMessage(frozen)}, guard)
	return verifyReceipt(result, err, session, operation)
}

// checkActionState 职责：主动核对单机、位置和游戏时钟；使用：预演前及落盘前；边界：只取同代次遥测快照，敌情放行由独立授权校验。
func (v bridgeView) checkActionState(ctx context.Context) (BridgeSnapshot, error) {
	current, err := v.state(ctx)
	if err != nil {
		return BridgeSnapshot{}, err
	}
	expected := v.session
	before, err := strconv.ParseInt(expected.Tick, 10, 64)
	after, _ := strconv.ParseInt(current.Tick, 10, 64)
	if err != nil || before < 0 || after < before || current.SessionID != expected.SessionID || current.Phase != "running" || current.Mode != "single" || current.Mode != expected.Mode || current.SaveRef != expected.SaveRef || !samePlanet(current.PlanetID, expected.PlanetID) {
		return BridgeSnapshot{}, errors.New("动作前进档、模式、位置或游戏时钟已变化")
	}
	return v.controlState()
}

// controlState 职责：复核不可豁免的物理条件并取出同代次敌情；使用：每次主动查档后和真实发送前；边界：只在内存中访问状态，不执行策略或网络写。
func (v bridgeView) controlState() (BridgeSnapshot, error) {
	m := v.manager
	m.mu.RLock()
	s := m.snapshot
	expected := v.session
	valid := v.validLocked() && s.ControlEpoch == v.epoch && s.Session.SessionID == expected.SessionID &&
		s.Session.Mode == "single" && s.Session.Phase == "running" && s.Session.SaveRef == expected.SaveRef && samePlanet(s.Session.PlanetID, expected.PlanetID)
	m.mu.RUnlock()
	if !valid {
		return BridgeSnapshot{}, errors.New("动作提交前连接、进档、契约或控制代次已变化")
	}
	return s, nil
}

// commit 职责：在最后一个可撤销时刻复核控制条件和策略；使用：意图落盘后的发送闭包；边界：网络写仅由 wire.writer 串行化，不持有管理器锁。
func (v bridgeView) commit(gate actionGate, send func() error) error {
	status, err := v.controlState()
	if err != nil {
		return err
	}
	if err = gate.authorize(status); err != nil {
		return err
	}
	return send()
}

// verifyReceipt 职责：核验游戏回执身份和 SDK 状态；使用：首次执行与 opcode 5 查回共用；边界：身份不符视作未知，不能重发。
func verifyReceipt(data map[string]any, err error, session, operation string) (map[string]any, error) {
	if err != nil {
		return nil, err
	}
	if data["sessionId"] != session || data["operationId"] != operation {
		return nil, errors.New("游戏动作回执身份不匹配")
	}
	switch data["status"] {
	case "pending", "applied", "partial", "rejected", "unchanged", "satisfied", "unverified":
		return data, nil
	default:
		return nil, errors.New("游戏动作回执状态无效")
	}
}

// PreviewRejection 只在真实写入前产生，保留原始预检依据。
type PreviewRejection struct {
	Data map[string]any
}

func (*PreviewRejection) Error() string { return "动作重新预检未通过" }
