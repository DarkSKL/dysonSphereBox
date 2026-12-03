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
}

// manufacturingPlacement 职责：保存制造配料前的装配状态；使用：仅在全部工序成功落位后创建；边界：实体参数在进入和退出缓存时各自拥有。
type manufacturingPlacement struct {
	key                       manufacturingPlacementKey
	objects                   []Object
	boundary                  []build.BoundaryPort
	version                   string
	directGroups, directItems int
	usedSubdivision           bool
	bytes                     int
}

// manufacturingPlacementCache 职责：按星球保留最近完成的制造阶段；使用：连接本任务后续重核；边界：替换同星记录，越过容量时跳过记录。
type manufacturingPlacementCache struct {
	mu      sync.Mutex
	entries map[int64]manufacturingPlacement
	bytes   int
	peak    int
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
		Setting                                                                                 build.Setting
		Preplaced                                                                               []Object
		Occupancy                                                                               [sha256.Size]byte
		Parallel, Workers, QuickTiers, Machines                                                 int
		Single, CanRelocate, Center, PowerBlocked, Subdivision, Controlled                      bool
	}{
		input.Resources.SHA256, plan.Plan.Dataset, plan.Plan.DataVersion, plan.Plan.GameVersion, req.GameVersion, options.Profile, req.Foundation, req.Name,
		input.Resources.Tick, plan.Plan.Productions, plan.BlockIDs, direct, options.Setting, req.Objects, directSiteOccupancy(*req),
		parallel, workers, quickTiers, plan.Plan.MachineCount, plan.SinglePlanet, plan.CanRelocate, plan.CenterRegionsOnly, powerBlocked, subdivision, search.Controlled(ctx),
	})
	if err != nil {
		return manufacturingPlacementKey{}
	}
	return manufacturingPlacementKey{req.PlanetID, sha256.Sum256(shape)}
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

// lookup 职责：查找相同前置实体和制造子图的结果；使用：每星开始制造时；边界：先前已经匹配的记录离开锁后只读。
func (c *manufacturingPlacementCache) lookup(key manufacturingPlacementKey) (manufacturingPlacement, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key.planetID]
	return entry, ok && entry.key == key
}

// remember 职责：存储已核验的制造实体和带口；使用：配料前冻结；边界：任务内估算上限 48 MiB，超限待其他星重核替换后可继续加入。
func (c *manufacturingPlacementCache) remember(key manufacturingPlacementKey, objects []Object, boundary []build.BoundaryPort, version string, groups, items int, subdivision bool) {
	bytes := 2048 + len(objects)*288 + len(boundary)*128
	for _, object := range objects {
		bytes += len(object.Building.Parameters)*4 + len(object.Building.RawTail) + len(object.Building.Content) + len(object.Module)
	}
	if bytes > manufacturingPlacementLimit {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	prior := c.entries[key.planetID]
	if c.bytes-prior.bytes+bytes > manufacturingPlacementLimit {
		return
	}
	if c.entries == nil {
		c.entries = make(map[int64]manufacturingPlacement)
	}
	c.entries[key.planetID] = manufacturingPlacement{key, cloneManufacturingObjects(objects), slices.Clone(boundary), version, groups, items, subdivision, bytes}
	c.bytes += bytes - prior.bytes
	c.peak = max(c.peak, c.bytes)
}

// peakBytes 职责：记录任务的累计缓存峰值；使用：性能诊断；边界：按实体的保守容量估算。
func (c *manufacturingPlacementCache) peakBytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return int64(c.peak)
}

// forget 职责：清除本星拒绝的放置复用；使用：后续终检判定当前回放不足时；边界：仅清除相同记录，并行任务已更新的记录继续保留。
func (c *manufacturingPlacementCache) forget(key manufacturingPlacementKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if prior, ok := c.entries[key.planetID]; ok && prior.key == key {
		c.bytes -= prior.bytes
		delete(c.entries, key.planetID)
	}
}

// shouldRetryManufacturingPlacement 职责：区分可能依赖制造位置的后置错误；使用：仅在已复用装配失败后；边界：实际负荷单纯大于额定发电时保留反馈。
func shouldRetryManufacturingPlacement(err error) bool {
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
	case "PLANET_PORT_SITE", "PLANET_STORAGE_SITE", "PLANET_FLEET_SITE", "PLANET_POWER_SITE", "PLANET_POWER_GRID", "PLANET_OCCUPIED":
		return true
	default:
		return false
	}
}
