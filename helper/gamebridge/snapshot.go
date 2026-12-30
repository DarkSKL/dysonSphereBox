package gamebridge

// 文件职责：公开只读游戏桥快照、状态变化与离散事件。
// 使用：管理器在内存中替换最新读数，订阅者按需消费。边界：不把可写 map、Schema 切片或动态编号泄漏给其他订阅者。

import (
	"context"
	"reflect"
	"slices"
	"time"
)

// BridgeState 职责：区分进程、插件、端点和游戏会话阶段；使用：渲染连接状态；边界：仅 connected_ingame 表示可读进档。
type BridgeState string

// 职责：统一六态取值；使用：管理器和前端快照；边界：握手中沿用等待态。
const (
	// GameOffline 表示没有普通游戏进程，不发布端点。
	GameOffline BridgeState = "game_offline"
	// BridgeMissing 表示未发现标准插件，允许手动尝试自定义路径。
	BridgeMissing BridgeState = "bridge_missing"
	// BridgeWaiting 表示已发布端点，等待插件完成协商。
	BridgeWaiting BridgeState = "bridge_waiting"
	// EndpointConflict 表示其他程序占用或无法安全发布端点。
	EndpointConflict BridgeState = "endpoint_conflict"
	// ConnectedMenu 表示目录就绪但尚无进档。
	ConnectedMenu BridgeState = "connected_menu"
	// ConnectedIngame 表示有效运行或暂停进档，不代表具备写权限。
	ConnectedIngame BridgeState = "connected_ingame"
)

// SessionState 职责：提取 opcode 3 与 7 的会话标量；使用：状态展示和写前核对；边界：空标识代表菜单或加载，tick 保留十进制字符串。
type SessionState struct {
	// SessionID 职责：标识当前进档，调用时随请求核对，菜单时为空。
	SessionID string `json:"sessionId"`
	// SaveRef 职责：保留可选存档引用，展示时使用，不能替代进档身份。
	SaveRef string `json:"saveRef"`
	// Phase 职责：描述运行阶段，暂停仍可读，只有运行中可提交。
	Phase string `json:"phase"`
	// Mode 职责：区分单机和联机，未确认时只读。
	Mode string `json:"mode"`
	// Tick 职责：保留十进制游戏时钟，用于检测读档回退，不转换为浮点。
	Tick string `json:"tick"`
	// PlanetID 职责：记录当前星球，位置校验时使用，太空或过渡期可为空。
	PlanetID *int `json:"planetId"`
}

// BridgeSnapshot 职责：提供当前进程、连接和进档的内存视图；使用：服务查询及合并推送；边界：缺失读数不表示空库存或敌情安全。
type BridgeSnapshot struct {
	// State 职责：展示游戏桥当前阶段，不能单独证明写入许可。
	State BridgeState `json:"state"`
	// ProcessStatus 职责：携带最近一次进程检测结果，建连后不再轮询。
	ProcessStatus
	// ControlEpoch 职责：作废旧动作和计划，控制前提失效时递增，不能替代玩家授权。
	ControlEpoch uint64 `json:"controlEpoch"`
	// Session 职责：展示连接内的会话状态，断线即清空。
	Session SessionState `json:"session"`
	// TelemetrySupported 表示本连接双方已协商运行时遥测，旧桥缺省关闭。
	TelemetrySupported bool `json:"telemetrySupported"`
	// Threat 为本进档最近的协议基线，缺失和不完整不能视作安全。
	Threat *TelemetryThreat `json:"threat"`
	// Summary 由桥接端按变化推送，不可用子块为 nil。
	Summary *TelemetrySummary `json:"summary"`
	// CatalogRevision 职责：标识当前连接目录版本，不能跨连接比较编号。
	CatalogRevision int64 `json:"catalogRevision"`
	// CapabilityCount 职责：展示已发现能力总数，包含尚未获准调用的能力。
	CapabilityCount int `json:"capabilityCount"`
	// LastError 职责：报告最近的连接、端点或订阅问题，供界面诊断。
	LastError string `json:"lastError"`
	// UpdatedAt 职责：记录本机状态更新毫秒时间，仅用于快照新鲜度。
	UpdatedAt int64 `json:"updatedAt"`
}

// EventType 职责：标识不能依赖前端节流传递的事件；使用：服务按类型订阅；边界：动作结算仍需按原身份校验。
type EventType string

// 职责：区分管理器内部事件；使用：按类型订阅；边界：不直接用作 Wails 事件名。
const (
	// CatalogChanged 提示重新装配能力，目录已经原子替换。
	CatalogChanged EventType = "catalogChanged"
	// SessionChanged 表示进档、模式、时钟回退或位置等控制前提发生变化。
	SessionChanged EventType = "sessionChanged"
	// ThreatPreempted 表示进入敌情冻结，同一轮持续威胁只触发一次。
	ThreatPreempted EventType = "threatPreempted"
	// ActionCompleted 携带 opcode 8 的原操作异步回执，供上层按身份结算。
	ActionCompleted EventType = "actionCompleted"
	// TelemetryEvent 表示原生离散世界事件，名称与参数来自协议载荷。
	TelemetryEvent EventType = "telemetryEvent"
	// ThreatChanged 表示非首次抢占的基线变化，包括解除和读数不完整。
	ThreatChanged EventType = "threatChanged"
	// SummaryChanged 在快照节流窗口内合并，通知插件读取最新摘要。
	SummaryChanged EventType = "summaryChanged"
	// Disconnected 通知调用方撤销与原连接关联的能力和计划。
	Disconnected EventType = "disconnected"
)

// BridgeEvent 职责：保留事件发生时的身份、版本和原始数据；使用：能力热挂载、敌情抢占及动作结算；边界：流事件按 Name 和 subscriptionId 区分来源。
type BridgeEvent struct {
	// Type 职责：指明分发原因，供订阅者区分状态变化与回执。
	Type EventType
	// ControlEpoch 职责：冻结事件发生时的代次，迟到事件不能授权新动作。
	ControlEpoch uint64
	// CatalogRevision 职责：标记事件所属目录，供订阅者重读最新契约。
	CatalogRevision int64
	// SessionID 职责：绑定原进档，回执不得用后续进档替代。
	SessionID string
	// Name 职责：标识流能力来源，协议控制事件可为空。
	Name string
	// Data 职责：提供本订阅独占的协议负载，断线通知可为空。
	Data map[string]any
}

// cloneObject 职责：复制解码后的 JSON 对象树；使用：发布状态、目录和回执；边界：仅处理协议解码产生的 JSON 类型。
func cloneObject(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	out := make(map[string]any, len(data))
	for k, v := range data {
		out[k] = cloneValue(v)
	}
	return out
}

// cloneValue 职责：复制嵌套容器；使用：cloneObject；边界：标量按值共享。
func cloneValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		return cloneObject(v)
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = cloneValue(item)
		}
		return out
	default:
		return v
	}
}

// clone 职责：隔离进程号、星球与读数；使用：状态快照离开管理器时；边界：只读标量直接拷贝。
func (s BridgeSnapshot) clone() BridgeSnapshot {
	s.PIDs = append([]uint32{}, s.PIDs...)
	if s.Session.PlanetID != nil {
		planet := *s.Session.PlanetID
		s.Session.PlanetID = &planet
	}
	s.Threat = copyPointer(s.Threat)
	if s.Threat != nil {
		s.Threat.PlanetID = copyPointer(s.Threat.PlanetID)
		s.Threat.StarID = copyPointer(s.Threat.StarID)
	}
	s.Summary = s.Summary.clone()
	return s
}

// Snapshot 职责：立即获取最新状态；使用：界面首帧和控制权核验；边界：不访问磁盘、不发送网络请求。
func (m *Manager) Snapshot() BridgeSnapshot {
	m.mu.RLock()
	s := m.snapshot
	m.mu.RUnlock()
	return s.clone()
}

// SubscribeStatus 职责：订阅合并后的状态变化；使用：先订阅，再用 Snapshot 读取首帧；边界：慢消费者只保留最新一帧，取消或停止时关闭。
func (m *Manager) SubscribeStatus() (<-chan BridgeSnapshot, func()) {
	ch := make(chan BridgeSnapshot, 1)
	m.mu.Lock()
	m.statuses[ch] = struct{}{}
	m.mu.Unlock()
	return ch, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, ok := m.statuses[ch]; ok {
			delete(m.statuses, ch)
			close(ch)
		}
	}
}

// Subscribe 职责：订阅指定事件，留空表示全部；使用：订阅后回补当前目录或未结算记录；边界：溢出时关闭该订阅，消费者须重新订阅并查回，不能静默缺帧。
func (m *Manager) Subscribe(types ...EventType) (<-chan BridgeEvent, func()) {
	ch := make(chan BridgeEvent, 64)
	m.mu.Lock()
	m.events[ch] = slices.Clone(types)
	m.mu.Unlock()
	return ch, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if _, ok := m.events[ch]; ok {
			delete(m.events, ch)
			close(ch)
		}
	}
}

// emitLocked 职责：按类型即时分发离散事件；使用：读协程持锁调用；边界：不等待业务层释放缓冲区。
func (m *Manager) emitLocked(kind EventType, name string, data map[string]any) {
	s := m.snapshot
	event := BridgeEvent{Type: kind, Name: name, SessionID: s.Session.SessionID, ControlEpoch: s.ControlEpoch, CatalogRevision: s.CatalogRevision}
	if id, ok := data["sessionId"].(string); ok {
		event.SessionID = id
	}
	for ch, filter := range m.events {
		if len(filter) != 0 && !slices.Contains(filter, kind) {
			continue
		}
		event.Data = cloneObject(data)
		select {
		case ch <- event:
		default:
			delete(m.events, ch)
			close(ch)
		}
	}
}

// touchLocked 职责：标记快照有变化；使用：修改内存状态后；边界：没有订阅者时不唤醒定时器。
func (m *Manager) touchLocked() {
	m.snapshot.UpdatedAt = time.Now().UnixMilli()
	if len(m.statuses) == 0 && len(m.events) == 0 {
		return
	}
	select {
	case m.dirty <- struct{}{}:
	default:
	}
}

// publishStatus 职责：按窗口合并增量并抑制相同内容；使用：每次启动一个发布协程；边界：空闲时阻塞等待，无周期唤醒。
func (m *Manager) publishStatus(ctx context.Context) {
	var last BridgeSnapshot
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.dirty:
		}
		timer := time.NewTimer(statusInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		m.mu.Lock()
		select {
		case <-m.dirty:
		default:
		}
		current := m.snapshot
		current.UpdatedAt = 0
		if !reflect.DeepEqual(last, current) {
			if !reflect.DeepEqual(last.Summary, current.Summary) {
				m.emitLocked(SummaryChanged, "", nil)
			}
			last = current
			for ch := range m.statuses {
				select {
				case <-ch:
				default:
				}
				ch <- m.snapshot.clone()
			}
		}
		m.mu.Unlock()
	}
}
