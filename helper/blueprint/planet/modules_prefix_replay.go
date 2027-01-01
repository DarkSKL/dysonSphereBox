package planet

// 文件职责：重用同任务已经终检的制造实体；使用：同星制造行保持不变，或仅在末尾追加工区。
// 边界：当前矿/光子和地形仍实查，所有带口、塔站、电力和原版终检沿用本档合同。

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"slices"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/quant"
)

type manufacturingPrefix struct {
	rows int
	seal [sha256.Size]byte
}

type manufacturingPrefixReplayKey struct{}

// WithManufacturingPrefixReplay 职责：为充分开发任务启用已验制造几何复放；边界：只在同行星、同任务内按当前施工合同再验。
func WithManufacturingPrefixReplay(ctx context.Context) context.Context {
	return context.WithValue(ctx, manufacturingPrefixReplayKey{}, true)
}

func manufacturingPrefixEnabled(ctx context.Context) bool {
	enabled, _ := ctx.Value(manufacturingPrefixReplayKey{}).(bool)
	return enabled
}

func manufacturingPrefixInput(input ProductionRequest, rows int) manufacturingPrefix {
	p, options := input.Plan, input.Options
	if rows <= 0 || rows > len(p.Plan.Productions) || len(p.BlockIDs) != len(p.Plan.Productions) ||
		input.Resources.SHA256 == "" || p.SinglePlanet {
		return manufacturingPrefix{}
	}
	for _, id := range p.BlockIDs[:rows] {
		if id == "" {
			return manufacturingPrefix{}
		}
	}
	data, err := json.Marshal(struct {
		Snapshot, Dataset, DataVersion, DataGameVersion, GameVersion, Foundation, Profile string
		Tick                                                                              int64
		Setting                                                                           manufacturingSettings
		DroneCargo                                                                        int
		DroneSpeed                                                                        float64
		Blocks                                                                            []string
		Rows                                                                              []quant.Production
	}{input.Resources.SHA256, p.Plan.Dataset, p.Plan.DataVersion, p.Plan.GameVersion, options.GameVersion, options.Foundation, options.Profile,
		input.Resources.Tick, options.manufacturingSettings(), options.DroneCargo, options.DroneSpeed, p.BlockIDs[:rows], p.Plan.Productions[:rows]})
	if err != nil {
		return manufacturingPrefix{}
	}
	return manufacturingPrefix{rows: rows, seal: sha256.Sum256(data)}
}

// lookupManufacturingPrefix 只取通过终检并发布的旧记录，行或选项不同时不展开缓存。
func (c *manufacturingPlacementCache) lookupManufacturingPrefix(key manufacturingPlacementKey, input ProductionRequest) (manufacturingPlacement, bool) {
	c.mu.Lock()
	entry, ok := c.entries[key.slot()]
	c.mu.Unlock()
	// 扩采改变了制造前的矿机和塔位时，整段制造仍可能原样可用。回放前按当前实物重查占地。
	if !ok || entry.prefix.rows <= 0 || entry.prefix.rows > len(input.Plan.Plan.Productions) ||
		entry.prefix != manufacturingPrefixInput(input, entry.prefix.rows) {
		return manufacturingPlacement{}, false
	}
	return decodeManufacturingPlacement(entry, nil)
}

// rebaseManufacturingPrefix 保证原局部实体及带口只指向所复放的对象，然后消去旧前序号偏移。
func rebaseManufacturingPrefix(saved *manufacturingPlacement) bool {
	if len(saved.objects) == 0 {
		return false
	}
	first := saved.objects[0].Building.Index
	if first < 0 {
		return false
	}
	last := int64(first) + int64(len(saved.objects))
	within := func(index int32) bool { return index >= first && int64(index) < last }
	for j, o := range saved.objects {
		b := o.Building
		if int64(b.Index) != int64(first)+int64(j) || b.InputObjIdx >= 0 && !within(b.InputObjIdx) || b.OutputObjIdx >= 0 && !within(b.OutputObjIdx) {
			return false
		}
	}
	for _, port := range saved.boundary {
		if int64(port.BuildingIndex) < int64(first) || int64(port.BuildingIndex) >= last {
			return false
		}
	}
	saved.boundary = slices.Clone(saved.boundary)
	for j := range saved.objects {
		b := &saved.objects[j].Building
		b.Index -= first
		if b.InputObjIdx >= 0 {
			b.InputObjIdx -= first
		}
		if b.OutputObjIdx >= 0 {
			b.OutputObjIdx -= first
		}
	}
	for j := range saved.boundary {
		saved.boundary[j].BuildingIndex -= int(first)
	}
	return true
}

// replayManufacturingPrefix 职责：按当前占地回放已验工区。使用：同向优先，反向矿路没有对应前缀时可借用同星正向布局。
// 边界：只借制造实体，沿用重编号、障碍与地形检查；后续校验失败仍由原工区回退路径重新搜索。
func replayManufacturingPrefix(ctx context.Context, req *Request, input ProductionRequest, cache *manufacturingPlacementCache, key manufacturingPlacementKey, occupied *obstacleIndex, catalog *placement.Catalog, boundary *[]build.BoundaryPort) (manufacturingPlacement, bool) {
	saved, ok := cache.lookupManufacturingPrefix(key, input)
	if !ok && key.reverse && input.Options.reverseMineHeading && ctx.Err() == nil {
		forward := key
		forward.reverse = false
		saved, ok = cache.lookupManufacturingPrefix(forward, input)
	}
	if !ok || ctx.Err() != nil || !rebaseManufacturingPrefix(&saved) || req.siteOccupied(ctx, saved.objects, *occupied, catalog) ||
		req.terrainConflict(saved.objects, catalog) || ctx.Err() != nil {
		return manufacturingPlacement{}, false
	}
	attachManufacturing(req, saved.objects, saved.boundary, saved.version, occupied, catalog, boundary)
	return saved, true
}
