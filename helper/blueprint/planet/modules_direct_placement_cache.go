package planet

// 文件职责：复用同任务中通过施工的直连工区。复放后仍按当前真实占地、地形和端口合同核验。

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"sync"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/quant"
)

type placedDirectKey struct {
	planet int64
	seal   [sha256.Size]byte
}

type placedDirectGroup struct {
	objects       []Object
	ports         []build.BoundaryPort
	internalItems []int
	version       string
	bytes         int
}

type placedDirectCache struct {
	mu      sync.Mutex
	entries map[placedDirectKey]placedDirectGroup
	order   []placedDirectKey
	bytes   int
	peak    int
}

// directPlacementSeal 在调用时核对原版形状、准确物流和该组当前生产行。真实矿区占地由命中后的碰撞检测负责。
func directPlacementSeal(input ProductionRequest, group []int, parallel int, region build.DensityLatitudeOption) placedDirectKey {
	rows := make([]quant.Production, len(group))
	for i, index := range group {
		rows[i] = input.Plan.Plan.Productions[index]
	}
	base := input.Plan.Plan
	shape, e := json.Marshal(struct {
		Snapshot, Dataset, DataVersion, GameVersion, Profile, Region string
		Tick                                                         int64
		Group                                                        []int
		Rows                                                         []quant.Production
		Setting                                                      manufacturingSettings
		Parallel                                                     int
		First, Single, Center                                        bool
	}{input.Resources.SHA256, base.Dataset, base.DataVersion, base.GameVersion, input.Options.Profile, region.Value, input.Resources.Tick,
		group, rows, input.Options.manufacturingSettings(), parallel, input.Options.firstVerifiedLayout, input.Plan.SinglePlanet, input.Plan.CenterRegionsOnly})
	if e != nil {
		return placedDirectKey{}
	}
	return placedDirectKey{input.Plan.PlanetID, sha256.Sum256(shape)}
}

// replay 先验证当前地形和先前工区的相交情况，再返回可按本轮索引接入的私有实体。
func (c *placedDirectCache) replay(ctx context.Context, key placedDirectKey, req *Request, occupied obstacleIndex, catalog *placement.Catalog) (placedDirectGroup, bool) {
	c.mu.Lock()
	cached, ok := c.entries[key]
	c.mu.Unlock()
	if !ok || ctx.Err() != nil || req.siteOccupied(ctx, cached.objects, occupied, catalog) || req.terrainConflict(cached.objects, catalog) {
		return placedDirectGroup{}, false
	}
	cached.objects = cloneManufacturingObjects(cached.objects)
	return cached, true
}

// remember 保留原模板的局部引用和已核验的带口。按实体量限制同任务缓存，占用满后丢弃最早的工区。
func (c *placedDirectCache) remember(key placedDirectKey, objects []Object, template moduleTemplate) {
	summary := template.generated.LogisticsSummary
	if key.planet == 0 || summary == nil || len(objects) == 0 {
		return
	}
	const limit = 24 << 20
	bytes := len(objects)*288 + len(summary.ExternalPorts)*128 + 2048
	for _, o := range objects {
		bytes += 4*len(o.Building.Parameters) + len(o.Building.RawTail) + len(o.Building.Content) + len(o.Module)
	}
	if bytes > limit {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[placedDirectKey]placedDirectGroup{}
	}
	if _, ok := c.entries[key]; ok {
		return
	}
	for c.bytes+bytes > limit && len(c.order) > 0 {
		oldest := c.order[0]
		c.order = c.order[1:]
		c.bytes -= c.entries[oldest].bytes
		delete(c.entries, oldest)
	}
	var items []int
	for _, lane := range summary.Lanes {
		if lane.InternalConnected {
			items = append(items, lane.ItemID)
		}
	}
	c.entries[key] = placedDirectGroup{cloneManufacturingObjects(objects), slices.Clone(summary.ExternalPorts), items, template.document.GameVersion, bytes}
	c.order = append(c.order, key)
	c.bytes += bytes
	c.peak = max(c.peak, c.bytes)
}

// peakBytes 返回工区缓存实体与端口的累计峰值估算。
func (c *placedDirectCache) peakBytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return int64(c.peak)
}
