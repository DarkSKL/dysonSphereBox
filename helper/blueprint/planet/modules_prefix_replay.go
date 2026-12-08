package planet

// 文件职责：重用同任务已经终检的制造实体前缀；使用：同星原样保留制造行，仅追加工区。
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
		Setting                                                                           build.Setting
		Blocks                                                                            []string
		Rows                                                                              []quant.Production
	}{input.Resources.SHA256, p.Plan.Dataset, p.Plan.DataVersion, p.Plan.GameVersion, options.GameVersion, options.Foundation, options.Profile,
		input.Resources.Tick, options.Setting, p.BlockIDs[:rows], p.Plan.Productions[:rows]})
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
	if !ok || entry.prefix.rows <= 0 || entry.prefix.rows >= len(input.Plan.Plan.Productions) ||
		entry.prefix != manufacturingPrefixInput(input, entry.prefix.rows) {
		return manufacturingPlacement{}, false
	}
	return decodeManufacturingPlacement(entry)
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

func replayManufacturingPrefix(ctx context.Context, req *Request, input ProductionRequest, cache *manufacturingPlacementCache, key manufacturingPlacementKey, occupied *obstacleIndex, catalog *placement.Catalog, boundary *[]build.BoundaryPort) (manufacturingPlacement, bool) {
	saved, ok := cache.lookupManufacturingPrefix(key, input)
	if !ok || ctx.Err() != nil || !rebaseManufacturingPrefix(&saved) || req.siteOccupied(ctx, saved.objects, *occupied, catalog) ||
		req.terrainConflict(saved.objects, catalog) || ctx.Err() != nil {
		return manufacturingPlacement{}, false
	}
	attachManufacturing(req, saved.objects, saved.boundary, saved.version, occupied, catalog, boundary)
	return saved, true
}
