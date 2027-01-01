package planet

// 职责：保留整星制造阶段已经通过的实体和带口；使用：同任务同占地重新核验时；边界：制造配料、接收、供电和终检继续使用当前合同。

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"sync"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
)

// manufacturingPlacementKey 职责：核对固定存档、当前制造子图和实物前缀；使用：超限前先匹配摘要；边界：外运对端和供电量只通过实际占地及搜索规则影响键。
type manufacturingPlacementKey struct {
	planetID int64
	seal     [sha256.Size]byte
	reverse  bool
}

// manufacturingPlacementSlot 保留两种实际矿区朝向，避免比较后覆盖另一份严格通过的工地。
type manufacturingPlacementSlot struct {
	planetID int64
	reverse  bool
}

// slot 将实际矿区朝向作为同星缓存分槽，不降低完整占地指纹的匹配要求。
func (key manufacturingPlacementKey) slot() manufacturingPlacementSlot {
	return manufacturingPlacementSlot{key.planetID, key.reverse}
}

// manufacturingPlacement 职责：保存制造配料前的装配状态；使用：仅在全部工序成功落位后创建；边界：实体参数在进入和退出缓存时各自拥有。
type manufacturingPlacement struct {
	key                       manufacturingPlacementKey
	objects                   []Object
	payload                   []byte
	objectCount               int
	boundary                  []build.BoundaryPort
	version                   string
	directGroups, directItems int
	usedSubdivision           bool
	usedFastSite              bool
	prefix                    manufacturingPrefix
	bytes                     int
}

// manufacturingPlacementCache 职责：按同星同朝向保留最近完成的制造阶段；使用：本任务后续重核；边界：正反共享一个总额度。
type manufacturingPlacementCache struct {
	mu      sync.Mutex
	entries map[manufacturingPlacementSlot]manufacturingPlacement
	bytes   int
	pending int
	peak    int
	rejects int64
}

// manufacturingPlacementLimit 职责：限制整个任务的累计放置记录；使用：用实体和固定开销估算；边界：不包括正在生成的原始候选或回放副本。
const manufacturingPlacementLimit = 48 << 20

// manufacturingPlacementInput 职责：收集制造几何与真实占地；使用：正常未限额搜索；边界：快照不完整或不可比较时回到原落位路径。
func manufacturingPlacementInput(ctx context.Context, req *Request, input ProductionRequest, direct directModules, parallel, workers, quickTiers int, powerBlocked bool) manufacturingPlacementKey {
	if input.Resources.SHA256 == "" || buildcore.CandidateBudgetLimited(ctx) {
		return manufacturingPlacementKey{}
	}
	plan, options := input.Plan, input.Options
	subdivision := options.subdivision != nil && !options.subdivision.retryWhole
	shape, err := json.Marshal(struct {
		Snapshot, Dataset, DataVersion, DataGameVersion, GameVersion, Profile, Foundation, Name string
		Tick                                                                                    int64
		Productions                                                                             []quant.Production
		BlockIDs                                                                                []string
		Direct                                                                                  directModules
		Setting                                                                                 manufacturingSettings
		Preplaced                                                                               []Object
		Occupancy                                                                               [sha256.Size]byte
		DroneCargo                                                                              int
		DroneSpeed                                                                              float64
		Parallel, Workers, QuickTiers, Machines                                                 int
		Single, CanRelocate, Center, PowerBlocked, Subdivision, Controlled, Fast, PairFirst     bool
		ReuseDirect                                                                             bool
	}{
		input.Resources.SHA256, plan.Plan.Dataset, plan.Plan.DataVersion, plan.Plan.GameVersion, req.GameVersion, options.Profile, req.Foundation, req.Name,
		input.Resources.Tick, plan.Plan.Productions, plan.BlockIDs, direct, options.manufacturingSettings(), manufacturingPrefixGeometry(req.Objects), directSiteOccupancy(*req),
		options.DroneCargo, options.DroneSpeed, parallel, workers, quickTiers, plan.Plan.MachineCount, plan.SinglePlanet, plan.CanRelocate, plan.CenterRegionsOnly, powerBlocked, subdivision, search.Controlled(ctx),
		!powerBlocked && fastSiteFirstPass(input, direct, parallel, 0, false) || direct != nil && singleVerifiedSitePass(input, parallel, false), pairFirstSitePass(input, parallel, powerBlocked),
		reuseDirectOnRepair(input, false),
	})
	if err != nil {
		return manufacturingPlacementKey{}
	}
	return manufacturingPlacementKey{planetID: req.PlanetID, seal: sha256.Sum256(shape), reverse: options.reverseMineHeading}
}

// manufacturingPrefixGeometry 去掉前序新塔首货槽的远程供需角色；塔位、实体连接和其余参数不变。
// 角色不影响制造选址，原参数仍由当前合同的端口分配及整星终检使用。
func manufacturingPrefixGeometry(objects []Object) []Object {
	var prefix []Object
	for i, obj := range objects {
		building := obj.Building
		if building.ItemID != 2104 || building.ModelIndex != 50 || len(building.Parameters) != 2048 {
			continue
		}
		role := building.Parameters[2]
		if role != 1 && role != 2 {
			continue
		}
		if prefix == nil {
			prefix = slices.Clone(objects)
		}
		params := slices.Clone(building.Parameters)
		params[2] = 0
		prefix[i].Building.Parameters = params
	}
	if prefix == nil {
		return objects
	}
	return prefix
}

// cloneManufacturingObjects 职责：复制装配实体与可改写参数；使用：缓存输入和输出；边界：物流塔槽位与远程耗材设置必须由本次调用单独拥有。
func cloneManufacturingObjects(objects []Object) []Object {
	cloned := slices.Clone(objects)
	for i := range cloned {
		cloned[i].Building.Parameters = slices.Clone(cloned[i].Building.Parameters)
		cloned[i].Building.RawTail = slices.Clone(cloned[i].Building.RawTail)
	}
	return cloned
}

// lookup 职责：按完整施工键接续当前矿区和光子设备。使用：精确命中时直接还原整段实体。
// 边界：命中后使用当前前置实体的真实参数，缓存记录离开锁后只读。
func (c *manufacturingPlacementCache) lookup(key manufacturingPlacementKey, preplaced []Object) (manufacturingPlacement, bool) {
	c.mu.Lock()
	entry, ok := c.entries[key.slot()]
	c.mu.Unlock()
	if !ok || entry.key != key {
		return manufacturingPlacement{}, false
	}
	return decodeManufacturingPlacement(entry, preplaced)
}

// decodeManufacturingPlacement 将制造实体直接放在前置实体之后，避免解码和追加各分配一整段。
// 只有整页校验通过后才交给调用方，不能借用当前占地的空余容量暂存尚未通过的实体。
func decodeManufacturingPlacement(entry manufacturingPlacement, preplaced []Object) (manufacturingPlacement, bool) {
	n := len(preplaced) + entry.objectCount
	objects := make([]Object, n, n+len(entry.boundary))
	if !decodePlacementPages(entry.payload, objects[len(preplaced):]) {
		return manufacturingPlacement{}, false
	}
	copy(objects, preplaced)
	entry.objects = objects
	return entry, true
}

// manufacturingPlacementBytes 估算实体、参数与端口占用；已验证和暂存共用此尺度。
func manufacturingPlacementBytes(objects []Object, boundary []build.BoundaryPort) int {
	bytes := 2048 + len(objects)*288 + len(boundary)*128
	for _, object := range objects {
		bytes += len(object.Building.Parameters)*4 + len(object.Building.RawTail) + len(object.Building.Content) + len(object.Module) + len(object.Building.RecordLayout)
	}
	return bytes
}

// compactManufacturingPlacement 保存全精度实体；先限制展开大小，再按实际压缩容量记账。
func compactManufacturingPlacement(ctx context.Context, objects []Object, boundary []build.BoundaryPort) ([]byte, int) {
	if ctx.Err() != nil || manufacturingPlacementBytes(objects, boundary) > manufacturingPlacementLimit {
		return nil, 0
	}
	payload := encodePlacementPages(ctx, objects)
	if payload == nil {
		return nil, 0
	}
	return payload, 2048 + cap(payload) + len(boundary)*128
}

// manufacturingPlacementRecord 编码一次，后续可尝试不同的缓存准入路径。
func manufacturingPlacementRecord(ctx context.Context, key manufacturingPlacementKey, objects []Object, boundary []build.BoundaryPort, version string, groups, items int, subdivision, usedFast bool) *manufacturingPlacement {
	payload, count := compactManufacturingPlacement(ctx, objects, boundary)
	if payload == nil {
		return nil
	}
	return &manufacturingPlacement{key: key, payload: payload, objectCount: len(objects), boundary: slices.Clone(boundary),
		version: version, directGroups: groups, directItems: items, usedSubdivision: subdivision, usedFastSite: usedFast, bytes: count}
}

// rememberPrepared 保留普通精确合同的原有准入。未等终检的几何不能携带跨档前缀。
func (c *manufacturingPlacementCache) rememberPrepared(entry *manufacturingPlacement) {
	c.mu.Lock()
	defer c.mu.Unlock()
	prior := c.entries[entry.key.slot()]
	if c.bytes+c.pending-prior.bytes+entry.bytes > manufacturingPlacementLimit {
		c.rejects++
		return
	}
	exact := *entry
	exact.prefix = manufacturingPrefix{}
	c.store(exact)
}

// remember 职责：存储普通精确合同；使用：配料前冻结；边界：未终检记录不提供跨档前缀。
func (c *manufacturingPlacementCache) remember(key manufacturingPlacementKey, objects []Object, boundary []build.BoundaryPort, version string, groups, items int, subdivision bool) {
	if entry := manufacturingPlacementRecord(context.Background(), key, objects, boundary, version, groups, items, subdivision, false); entry != nil {
		c.rememberPrepared(entry)
	}
}

// holdPrepared 限制未终检的几何额度。失败后同份压缩体仍可根据原语义用于普通精确合同。
func (c *manufacturingPlacementCache) holdPrepared(entry *manufacturingPlacement) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.bytes+c.pending+entry.bytes > manufacturingPlacementLimit {
		c.rejects++
		return false
	}
	c.pending += entry.bytes
	c.peak = max(c.peak, c.bytes+c.pending)
	return true
}

// prepareFast 冻结配料前的几何，但只有整星完整原版校验成功才允许其它候选读到。
func (c *manufacturingPlacementCache) prepareFast(key manufacturingPlacementKey, objects []Object, boundary []build.BoundaryPort, version string, groups, items int, subdivision, usedFast bool) *manufacturingPlacement {
	entry := manufacturingPlacementRecord(context.Background(), key, objects, boundary, version, groups, items, subdivision, usedFast)
	if entry == nil || !c.holdPrepared(entry) {
		return nil
	}
	return entry
}

// finishFast 回收暂存额度，成功的几何才正式加入本任务复用。
func (c *manufacturingPlacementCache) finishFast(entry *manufacturingPlacement, verified bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pending -= entry.bytes
	if verified {
		c.store(*entry)
	}
}

// store 在持锁时替换同星同朝向的回执，保留实际缓存字节和峰值。
func (c *manufacturingPlacementCache) store(entry manufacturingPlacement) {
	if c.entries == nil {
		c.entries = make(map[manufacturingPlacementSlot]manufacturingPlacement)
	}
	prior := c.entries[entry.key.slot()]
	c.entries[entry.key.slot()] = entry
	c.bytes += entry.bytes - prior.bytes
	c.peak = max(c.peak, c.bytes+c.pending)
}

// peakBytes 职责：记录任务的累计缓存峰值；使用：性能诊断；边界：按实体的保守容量估算。
func (c *manufacturingPlacementCache) peakBytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return int64(c.peak)
}

// capacityRejects 只统计总额度耗尽，不混入合同不匹配或未通过终检。
func (c *manufacturingPlacementCache) capacityRejects() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rejects
}

// forget 职责：清除本星拒绝的放置复用；使用：后续终检判定当前回放不足时；边界：仅清除相同记录，并行任务已更新的记录继续保留。
func (c *manufacturingPlacementCache) forget(key manufacturingPlacementKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if prior, ok := c.entries[key.slot()]; ok && prior.key == key {
		c.bytes -= prior.bytes
		delete(c.entries, key.slot())
	}
}

// shouldRetryManufacturingPlacement 职责：区分可能依赖制造位置的后置错误；使用：仅在已复用装配失败后；边界：实际负荷单纯大于额定发电时保留反馈。
func shouldRetryManufacturingPlacement(err error) bool {
	var collision *storagePolePlacementFailure
	if errors.As(err, &collision) {
		return true
	}
	var power *industryplan.PowerLoadError
	if errors.As(err, &power) {
		return power.AvailableMW != nil
	}
	var native *blueprint.Error
	if errors.As(err, &native) {
		return true
	}
	var geometry *Error
	if !errors.As(err, &geometry) {
		return false
	}
	switch geometry.Code {
	case "PLANET_PORT_SITE", "PLANET_STORAGE_SITE", "PLANET_FLEET_SITE", "PLANET_LOCAL_FLEET", "PLANET_POWER_SITE", "PLANET_POWER_GRID", "PLANET_OCCUPIED":
		return true
	default:
		return false
	}
}
