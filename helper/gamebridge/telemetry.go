package gamebridge

// 文件职责：解码协议级运行时遥测并维护当前存档的只读视图。
// 使用：唯一读协程按线上顺序消费 opcode 9。边界：未协商的包不生效，不做二次防抖或按能力名查询。

import (
	"encoding/json"
	"reflect"
	"strconv"
)

// TelemetryThreat 职责：保存桥接端判定的敌情基线；使用：抢占、提交保护和展示；边界：缺失或不完整的基线不能放行。
type TelemetryThreat struct {
	SessionID          string `json:"sessionId"`          // 菜单为空。
	Tick               string `json:"tick"`               // 原始时钟文本。
	CombatMode         bool   `json:"combatMode"`         // 是否启用战斗。
	Active             bool   `json:"active"`             // 桥接端已防抖的抢占信号。
	Reason             string `json:"reason"`             // 协议封闭原因。
	Incomplete         bool   `json:"incomplete"`         // 观测不完整时禁止写入。
	PlanetID           *int   `json:"planetId"`           // 敌情发生星球，可能与玩家所在星球不同。
	StarID             *int   `json:"starId"`             // 当前恒星。
	GroundAssaultCount int    `json:"groundAssaultCount"` // 地面进攻数。
	SpaceAssaultCount  int    `json:"spaceAssaultCount"`  // 太空进攻数。
}

// TelemetrySummary 职责：保存运行时摘要；使用：监控和模型现场切片；边界：未提供的子块保留空值，不伪造零读数。
type TelemetrySummary struct {
	SessionID   string                `json:"sessionId"`          // 所属进档。
	Tick        string                `json:"tick"`               // 采样时间。
	PlanetID    *int                  `json:"planetId"`           // 星球标识。
	StarID      *int                  `json:"starId"`             // 恒星标识。
	PlanetName  string                `json:"planetName"`         // 游戏提供的星球名。
	StarName    string                `json:"starName,omitempty"` // 所属恒星名，太空中用于定位星系。
	CombatMode  bool                  `json:"combatMode"`         // 战斗模式。
	Mecha       *TelemetryMecha       `json:"mecha"`              // 机甲读数。
	LocalPower  *TelemetryLocalPower  `json:"localPower"`         // 本地供电。
	GlobalPower *TelemetryGlobalPower `json:"globalPower"`        // 全局供电。
	Research    *TelemetryResearch    `json:"research"`           // 科研队列。
	Dyson       *TelemetryDyson       `json:"dyson"`              // 戴森球概况。
}

// TelemetryMecha 职责：描述机甲与背包；使用：低电量提醒和监控；边界：比例以 1 表示满值。
type TelemetryMecha struct {
	EnergyRatio   *float64 `json:"energyRatio"`   // 能量比例。
	HPRatio       *float64 `json:"hpRatio"`       // 生命比例。
	ShieldRatio   *float64 `json:"shieldRatio"`   // 护盾比例。
	SandCount     int64    `json:"sandCount"`     // 沙土数量。
	InventoryUsed *int     `json:"inventoryUsed"` // 已用格数。
	InventorySize *int     `json:"inventorySize"` // 总格数。
}

// TelemetryLocalPower 职责：描述本地电网；使用：缺电提醒；边界：所有功率为瓦。
type TelemetryLocalPower struct {
	CapacityW float64 `json:"capacityW"` // 容量。
	RequiredW float64 `json:"requiredW"` // 需求。
	ServedW   float64 `json:"servedW"`   // 实供。
	DeficitW  float64 `json:"deficitW"`  // 缺口。
	Shortage  bool    `json:"shortage"`  // 是否短缺。
}

// TelemetryGlobalPower 职责：描述全局发电需求；使用：监控；边界：不据此推断本地电网。
type TelemetryGlobalPower struct {
	FactoryCount int     `json:"factoryCount"` // 工厂数。
	CapacityW    float64 `json:"capacityW"`    // 发电容量。
	RequiredW    float64 `json:"requiredW"`    // 用电需求。
}

// TelemetryResearch 职责：描述当前科研；使用：监控进度；边界：队列为空时不推断已解锁。
type TelemetryResearch struct {
	CurrentTechID   *int     `json:"currentTechId"`   // 科技编号。
	CurrentTechName string   `json:"currentTechName"` // 名称。
	Progress        *float64 `json:"progress"`        // 进度。
	QueueLength     int      `json:"queueLength"`     // 队列长度。
}

// TelemetryDyson 职责：描述戴森球；使用：监控；边界：不重建详细结构。
type TelemetryDyson struct {
	GeneratedW float64 `json:"generatedW"` // 发电功率。
	RequestedW float64 `json:"requestedW"` // 请求功率。
	Sails      *int64  `json:"sails"`      // 帆数量。
}

// copyPointer 职责：复制可空值；使用：发布快照；边界：嵌套指针由上层显式复制。
func copyPointer[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// clone 职责：隔离可变子块；使用：公开快照；边界：内部只替换整份读数。
func (s *TelemetrySummary) clone() *TelemetrySummary {
	if s == nil {
		return nil
	}
	c := *s
	c.PlanetID, c.StarID = copyPointer(s.PlanetID), copyPointer(s.StarID)
	c.Mecha, c.LocalPower, c.GlobalPower = copyPointer(s.Mecha), copyPointer(s.LocalPower), copyPointer(s.GlobalPower)
	c.Research, c.Dyson = copyPointer(s.Research), copyPointer(s.Dyson)
	if m := c.Mecha; m != nil {
		m.EnergyRatio, m.HPRatio, m.ShieldRatio = copyPointer(m.EnergyRatio), copyPointer(m.HPRatio), copyPointer(m.ShieldRatio)
		m.InventoryUsed, m.InventorySize = copyPointer(m.InventoryUsed), copyPointer(m.InventorySize)
	}
	if r := c.Research; r != nil {
		r.CurrentTechID, r.Progress = copyPointer(r.CurrentTechID), copyPointer(r.Progress)
	}
	if c.Dyson != nil {
		c.Dyson.Sails = copyPointer(c.Dyson.Sails)
	}
	return &c
}

// telemetryFrame 职责：只接收已协商的三类帧；使用：首个权威会话前临时缓存；边界：拒绝不属于本进档的消息。
type telemetryFrame struct {
	Kind      string         `json:"kind"`      // 帧类型。
	SessionID string         `json:"sessionId"` // 进档身份。
	Tick      string         `json:"tick"`      // 游戏时钟。
	Event     string         `json:"event"`     // 离散事件名。
	Payload   map[string]any `json:"payload"`   // 事件内容。
	threat    *TelemetryThreat
	summary   *TelemetrySummary
}

// decodeTelemetry 职责：在锁外解码原生遥测；使用：协议读协程；边界：未知扩展忽略，缺少关键敌情字段视为不完整。
func decodeTelemetry(raw []byte) (f telemetryFrame, ok bool) {
	if json.Unmarshal(raw, &f) != nil {
		return f, false
	}
	switch f.Kind {
	case "threat":
		t := &TelemetryThreat{}
		var required struct{ Active, Incomplete, CombatMode *bool }
		if json.Unmarshal(raw, t) != nil || json.Unmarshal(raw, &required) != nil || required.Active == nil || required.Incomplete == nil || required.CombatMode == nil {
			t.Incomplete = true
		}
		switch t.Reason {
		case "none", "combat_disabled", "no_session", "ground_assault", "space_assault", "ground_threat_high", "space_threat_high":
		default:
			t.Incomplete = true
		}
		if f.SessionID != "" && t.Reason == "no_session" {
			t.Incomplete = true
		}
		f.threat = t
	case "summary":
		if json.Unmarshal(raw, &f.summary) != nil || f.summary == nil {
			return f, false
		}
	case "event":
		if f.Payload == nil || (f.Event != "tech_unlocked" && f.Event != "planet_changed") {
			return f, false
		}
	default:
		return f, false
	}
	return f, true
}

// applyTelemetryLocked 职责：检查会话归属并按线序替换快照；使用：opcode 9 或首个会话确定后的回放；边界：旧帧不能解除新敌情，离散事件绕过状态节流。
func (m *Manager) applyTelemetryLocked(f telemetryFrame) {
	if !m.knownSession {
		if len(m.pendingTelemetry) >= 16 {
			m.pendingTelemetry = m.pendingTelemetry[1:]
		}
		m.pendingTelemetry = append(m.pendingTelemetry, f)
		return
	}
	s := &m.snapshot
	if f.SessionID != s.Session.SessionID {
		return
	}
	tick, err := strconv.ParseInt(f.Tick, 10, 64)
	if f.SessionID == "" {
		if f.threat == nil || f.threat.Reason != "no_session" {
			return
		}
	} else if (err != nil || tick < 0) && f.Kind != "event" {
		return
	}
	if f.Kind == "event" {
		m.emitLocked(TelemetryEvent, f.Event, f.Payload)
		return
	}
	var previous string
	switch {
	case f.threat != nil:
		// 敌情由桥接端全局扫描，来源星球不一定是当前星球。
		if s.Threat != nil {
			previous = s.Threat.Tick
		}
	case f.summary != nil:
		// 离开或进入星球时，nil 与非 nil 也属于位置变化。旧摘要不得恢复前一位置的电网和时钟。
		if !samePlanet(f.summary.PlanetID, s.Session.PlanetID) {
			return
		}
		if s.Summary != nil {
			previous = s.Summary.Tick
		}
	default:
		return
	}
	if last, e := strconv.ParseInt(previous, 10, 64); e == nil && tick < last {
		return
	}
	if current, e := strconv.ParseInt(s.Session.Tick, 10, 64); e == nil && tick > current {
		s.Session.Tick = f.Tick
	}
	if f.threat != nil {
		if reflect.DeepEqual(f.threat, s.Threat) {
			return
		}
		previous := s.Threat
		s.Threat = f.threat
		// 事件保留到达时的判定，消费较晚时也不能把持续警报误读为解除。
		if previous == nil || previous.Active != f.threat.Active || previous.Incomplete != f.threat.Incomplete {
			kind := ThreatChanged
			if (previous == nil || !previous.Active) && f.threat.Active {
				s.ControlEpoch++
				kind = ThreatPreempted
			}
			m.emitLocked(kind, f.threat.Reason, map[string]any{"active": f.threat.Active, "incomplete": f.threat.Incomplete})
		}
	} else {
		s.Summary = f.summary
	}
	m.touchLocked()
}
