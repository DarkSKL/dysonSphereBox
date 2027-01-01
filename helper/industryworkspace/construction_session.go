package industryworkspace

// 文件职责：复用同一施工合同的已核验实物与分图。使用：订单内分工候选及同档新订单；边界：只有成功订单发布共享回执。
import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/json"
	"runtime"
	"sync"
	"sync/atomic"

	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
)

const constructionSessionBytes = 64 << 20
const constructionSessionEntries = 96

type constructionKey [sha256.Size]byte

// constructionEntry 将不可变的蓝图文本与核验元数据分别保存。使用：会话 LRU；边界：分图只保留实际交付文本。
type constructionEntry struct {
	key     constructionKey
	encoded []byte
	codes   []string
	witness *planet.MiningWitness
	bytes   int
}

type constructionCache struct {
	mu      sync.Mutex
	order   list.List
	entries map[constructionKey]*list.Element
	bytes   int
}

func (c *constructionCache) load(key constructionKey, requireWitness bool) constructionEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[key]
	if e == nil {
		return constructionEntry{}
	}
	entry := e.Value.(constructionEntry)
	if requireWitness && entry.witness == nil {
		return constructionEntry{}
	}
	c.order.MoveToBack(e)
	return entry
}

// store 保存已冻结回执；使用：任务缓存及提交；边界：尺寸同时计入元数据和实际交付文本。
func (c *constructionCache) store(entry constructionEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.storeLocked(entry)
}

// storeLocked 在持锁批处理中写入回执；使用：订单发布；边界：调用者持有目标缓存的锁。
func (c *constructionCache) storeLocked(entry constructionEntry) {
	if entry.bytes <= 0 || entry.bytes > constructionSessionBytes {
		return
	}
	if c.entries == nil {
		c.entries = make(map[constructionKey]*list.Element)
	}
	if e := c.entries[entry.key]; e != nil {
		old := e.Value.(constructionEntry)
		if old.witness != nil || entry.witness == nil {
			c.order.MoveToBack(e)
			return
		}
		// 同一施工键第一次带回完整矿区时，替换整份旧回执，避免把凭证附在不同施工结果上。
		c.order.Remove(e)
		c.bytes -= old.bytes
		delete(c.entries, entry.key)
	}
	for c.bytes+entry.bytes > constructionSessionBytes || c.order.Len() >= constructionSessionEntries {
		old := c.order.Remove(c.order.Front()).(constructionEntry)
		c.bytes -= old.bytes
		delete(c.entries, old.key)
	}
	c.entries[entry.key] = c.order.PushBack(entry)
	c.bytes += entry.bytes
}

// ConstructionSession 职责：持有选档内的已验实物。使用：成功选档时创建。边界：换档释放。
type ConstructionSession struct {
	committed   constructionCache
	development constructionWarmCache
}

type constructionTaskKey struct{}

// ConstructionTask 职责：单次订单先复用自己已核验的施工。使用：任务结束成功后提交；边界：取消和未验证整单的回执不发布。
type ConstructionTask struct {
	session     *ConstructionSession
	pending     constructionCache
	hits        atomic.Int64
	local       atomic.Int64
	development constructionWarmEntry
}

// WithConstructionTask 给逐星验证器注入订单私有的待提交缓存。
func WithConstructionTask(ctx context.Context, session *ConstructionSession) (context.Context, *ConstructionTask) {
	task := &ConstructionTask{session: session}
	return context.WithValue(ctx, constructionTaskKey{}, task), task
}

// Commit 只发布已经通过工作区验证的成功订单中的逐星回执。
func (task *ConstructionTask) Commit(ctx context.Context) {
	if task.session == nil || ctx.Err() != nil {
		return
	}
	task.pending.mu.Lock()
	defer task.pending.mu.Unlock()
	committed := &task.session.committed
	committed.mu.Lock()
	defer committed.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	for e := task.pending.order.Front(); e != nil; e = e.Next() {
		committed.storeLocked(e.Value.(constructionEntry))
	}
	if task.development.hint != nil {
		task.session.development.store(task.development)
	}
}

// Hits 报告此次订单跨单复用的逐星施工次数。
func (task *ConstructionTask) Hits() int64 { return task.hits.Load() }

// LocalHits 报告订单内重复使用本次核验回执的次数；与 Hits 的跨单计数独立。
func (task *ConstructionTask) LocalHits() int64 { return task.local.Load() }

// constructionLimits 保存存档技术的分图约束；使用：施工键及实际拆图；边界：锚点来自键所对应的整星结果。
type constructionLimits struct {
	Enabled                     bool
	MaxBuildings, MaxFoundation int
}

// dispatchEnergy 职责：补齐 FleetCargo 不向前端传递的派船字段。使用：施工签名和元数据回放。边界：与原货物顺序一一对应。
type dispatchEnergy struct {
	WarperRate   float64 // 逐货曲速补给。
	TripMJ       float64 // 单次派船最大扣电。
	Frequency    float64 // 每单位船时的发船频率。
	DirectRate   float64 // 按实际航向分组时已核实的直供出带量。
	FlowVesselMW float64 // 逐货种受船时与货量共同约束的功率上界，零沿用最大单位船时功率。
}

// dispatchEvidence 职责：统一提取内部船运参数。使用：施工签名与逐塔回执。边界：不按槽位船时二次缩放。
func dispatchEvidence(row industryplan.FleetCargo) dispatchEnergy {
	return dispatchEnergy{WarperRate: row.WarperRatePerMinute, TripMJ: row.MaxTripEnergyMJ, Frequency: row.TripsPerShipSecond, FlowVesselMW: row.FlowVesselMW, DirectRate: row.DirectRatePerMinute}
}

// siteConstructionKey 职责：区分同一存档的实物合同和施工策略；使用：查询或保存逐星回执。
// 边界：共塔、块编号与适用的试摆控制仍参与键，避免同货量却不同施工的合同串用。
func siteConstructionKey(ctx context.Context, selection Selection, input planet.ProductionRequest, limits constructionLimits) (constructionKey, bool) {
	if selection.SnapshotID == "" || input.Resources.SHA256 != selection.SnapshotID || input.Resources.Tick != selection.Tick {
		return constructionKey{}, false
	}
	plan := input.Plan
	if len(plan.Mines) > 0 && len(plan.Plan.Productions) == 0 {
		// 无制造行时不选制造纬区或模板。可迁星与单星标记仍参与采集后的供电预审。
		plan.CenterRegionsOnly, plan.DeferFactoryFallback, plan.RetryFactoryTemplates = false, false, false
	}
	// 内部轨道证据和逐目的星去程不出现在公开的 JSON，必须单独纳入实物复用键。
	type routeProof struct {
		Row                    industryplan.Route
		Lower, Upper, Outbound float64
	}
	proof := make([]routeProof, len(plan.OrbitRoutes))
	for i, r := range plan.OrbitRoutes {
		proof[i] = routeProof{r, r.OrbitMinMeters, r.OrbitMaxMeters, r.OutboundSeconds}
	}
	dispatch := make([]dispatchEnergy, len(plan.OutboundFleet))
	for i, row := range plan.OutboundFleet {
		dispatch[i] = dispatchEvidence(row)
	}
	data, err := json.Marshal(struct {
		Snapshot                                     string
		Tick                                         int64
		Plan                                         industryplan.PlanetPlan
		Inbound                                      []industryplan.InboundCargo
		Orbit                                        []routeProof
		WarpDisabled                                 bool
		MaterialQuote                                bool
		DirectChargeMW                               float64
		Dispatch                                     []dispatchEnergy
		Options                                      planet.ProductionOptions
		BlockIDs                                     []string
		CanRelocate, SinglePlanet, CenterRegionsOnly bool
		PackStorage                                  bool
		DeferFactoryFallback, RetryFactoryTemplates  bool
		Controlled                                   bool
		Limits                                       constructionLimits
		Workers                                      int
	}{
		Snapshot: selection.SnapshotID, Tick: selection.Tick, Plan: plan, Options: input.Options, BlockIDs: plan.BlockIDs,
		Inbound: plan.Inbound, WarpDisabled: plan.WarpDisabled, Dispatch: dispatch,
		Orbit:         proof,
		MaterialQuote: plan.MaterialQuote(), DirectChargeMW: plan.DirectChargeMW,
		CanRelocate: plan.CanRelocate, SinglePlanet: plan.SinglePlanet, CenterRegionsOnly: plan.CenterRegionsOnly,
		PackStorage:          plan.PackStorage,
		DeferFactoryFallback: plan.DeferFactoryFallback, RetryFactoryTemplates: plan.RetryFactoryTemplates,
		Controlled: search.Controlled(ctx), Limits: limits, Workers: runtime.GOMAXPROCS(0),
	})
	if err != nil {
		return constructionKey{}, false
	}
	return sha256.Sum256(data), true
}

// constructionMetadata 保存已核验统计和分图次序。使用：命中后重新构建可变元数据；边界：大蓝图以只读字符串独立存储。
type constructionMetadata struct {
	Layout planet.ProductionResult
	Parts  []ConstructionPart
	// LocalFreight 和 FuelFeedMW 保存补电报价的内部实测凭证，不能通过对外的 Actual JSON 冻结。
	// 保留 nil 与已核验零配送的区别，命中时重新绑定给逐星回执。
	IntakeTransfers []planet.IntakeTransfer // 分图重新定位中转塔与末端、核对派机时仍需这些坐标。
	LocalFreight    []quant.ItemRate
	FuelFeedMW      float64
	// 实物在途容量、直接接带上限和逐塔翘曲器均为跨候选重签的内部证据。
	InboundCapacity       map[int]int
	InboundSinks          []industryplan.InboundSink
	Dispatch              []dispatchEnergy
	Charging              []industryplan.StationCharge // 实装参数与船机补能依据。
	StartupReserveMW      float64                      // 启动时其他设备待机和燃料供给预留。
	PlanetaryChargeJoules int64                        // 行星站同步充电的每帧焦耳。
	WarperFeed            *industryplan.FleetStation
	SailingShares         map[int32]map[int]map[int64]float64
}

// load 优先读取本订单，再读取其他成功订单的回执；要求矿区凭证时，不计仅有蓝图的条目。
func (task *ConstructionTask) load(ctx context.Context, key constructionKey, requireWitness bool) (verifiedConstruction, bool) {
	if task == nil || task.session == nil || ctx.Err() != nil {
		return verifiedConstruction{}, false
	}
	entry := task.pending.load(key, requireWitness)
	local := entry.bytes != 0
	if !local {
		entry = task.session.committed.load(key, requireWitness)
	}
	var metadata constructionMetadata
	if len(entry.codes) == 0 || json.Unmarshal(entry.encoded, &metadata) != nil || len(metadata.Parts) != len(entry.codes) || ctx.Err() != nil {
		return verifiedConstruction{}, false
	}
	if p := metadata.Layout.Actual.Power; p != nil && p.RequiredMW > p.PowerMW+p.ExternalGridMW+1e-6 {
		return verifiedConstruction{}, false
	}
	metadata.Layout.IntakeTransfers = metadata.IntakeTransfers
	metadata.Layout.Actual.LocalFreight = metadata.LocalFreight
	metadata.Layout.Actual.FuelFeedMW = metadata.FuelFeedMW
	metadata.Layout.Actual.InboundCapacity = metadata.InboundCapacity
	metadata.Layout.Actual.InboundSinks = metadata.InboundSinks
	metadata.Layout.Actual.WarperFeed = metadata.WarperFeed
	metadata.Layout.Actual.SailingShares = metadata.SailingShares
	metadata.Layout.Actual.Charging = metadata.Charging
	metadata.Layout.Actual.StartupReserveMW = metadata.StartupReserveMW
	metadata.Layout.Actual.PlanetaryChargeJoules = metadata.PlanetaryChargeJoules
	dispatch := metadata.Dispatch
	for _, station := range metadata.Layout.Actual.Fleet {
		for i := range station.Cargo {
			if len(dispatch) == 0 {
				return verifiedConstruction{}, false
			}
			c := &station.Cargo[i]
			c.WarperRatePerMinute, c.MaxTripEnergyMJ, c.TripsPerShipSecond = dispatch[0].WarperRate, dispatch[0].TripMJ, dispatch[0].Frequency
			c.FlowVesselMW, c.DirectRatePerMinute = dispatch[0].FlowVesselMW, dispatch[0].DirectRate
			dispatch = dispatch[1:]
		}
	}
	if len(dispatch) > 0 {
		return verifiedConstruction{}, false
	}
	for i, code := range entry.codes {
		metadata.Parts[i].Code = code
	}
	if len(metadata.Parts) == 1 && metadata.Parts[0].Kind == "whole" {
		metadata.Layout.Blueprint = metadata.Parts[0].Code
	}
	if local {
		task.local.Add(1)
	} else {
		task.hits.Add(1)
	}
	return verifiedConstruction{layout: metadata.Layout, parts: metadata.Parts, witness: entry.witness}, true
}

// remember 保存经过本星校验且已完成分图的回执。边界：整图与分图只保存实际导出的那一份文本。
func (task *ConstructionTask) remember(ctx context.Context, key constructionKey, verified verifiedConstruction) {
	built, parts := verified.layout, verified.parts
	if task == nil || task.session == nil || ctx.Err() != nil || built.Blueprint == "" || len(parts) == 0 {
		return
	}
	entry := constructionEntry{key: key, codes: make([]string, len(parts))}
	metadata := constructionMetadata{Layout: built, IntakeTransfers: built.IntakeTransfers, Parts: make([]ConstructionPart, len(parts)),
		Charging: built.Actual.Charging, StartupReserveMW: built.Actual.StartupReserveMW,
		PlanetaryChargeJoules: built.Actual.PlanetaryChargeJoules,
		InboundCapacity:       built.Actual.InboundCapacity, InboundSinks: built.Actual.InboundSinks, WarperFeed: built.Actual.WarperFeed,
		SailingShares: built.Actual.SailingShares,
		LocalFreight:  built.Actual.LocalFreight, FuelFeedMW: built.Actual.FuelFeedMW}
	for _, station := range built.Actual.Fleet {
		for _, row := range station.Cargo {
			metadata.Dispatch = append(metadata.Dispatch, dispatchEvidence(row))
		}
	}
	metadata.Layout.Blueprint = ""
	for i, part := range parts {
		if part.Code == "" {
			return
		}
		entry.codes[i] = part.Code
		entry.bytes += len(part.Code)
		part.Code = ""
		metadata.Parts[i] = part
	}
	if entry.bytes > constructionSessionBytes {
		return
	}
	encoded, err := json.Marshal(metadata)
	if err != nil || ctx.Err() != nil {
		return
	}
	entry.encoded = encoded
	entry.bytes += len(encoded)
	if witnessBytes := verified.witness.RetainedBytes(); witnessBytes <= constructionSessionBytes-entry.bytes {
		entry.witness = verified.witness
		entry.bytes += witnessBytes
	}
	task.pending.store(entry)
}
