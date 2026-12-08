package planet

// 职责：缓存同档泵位与朝向的只读地形判定；使用：从岸线游标按段取用。
// 边界：矿点、实体、运输和候选预算每次仍由施工请求检查。

import (
	"context"
	"math"
	"sync"

	"DysonSphereBox/helper/saveanalysis"
)

// liquidShoreYaws 保留同一格四个方向的搜索优先级。
var liquidShoreYaws = [...]float64{90, -90, 0, 180}

// liquidShoreChunkSize 保证冷访问至多额外检查一小段地形。
const liquidShoreChunkSize = 64

// liquidShoreCache 在选档期持有有界的只读岸线数据。
type liquidShoreCache struct {
	mu      sync.Mutex
	entries map[liquidShoreKey]*liquidShore
}

// liquidShoreKey 用共享只读详情数组身份、液种与液位区分地形。指针随键存活，防止地址被重新分配。
type liquidShoreKey struct {
	planet, item                 int64
	level                        uint64
	precision, heightLen, modLen int
	heights                      *uint16
	modifications                *byte
}

// liquidShore 保存已完整检查的地形片段。
type liquidShore struct {
	chunks sync.Map
}

// liquidShoreChunk 按格号记录四个方向的地形判定。
type liquidShoreChunk [liquidShoreChunkSize]uint8

// cachedLiquidShore 职责：定位共享地形缓存；使用：真实资源详情和地形判定回调。
// 边界：无共享地形、无选档上下文或已缓存 32 星时，即时检查未缓存的星球。
func cachedLiquidShore(ctx context.Context, req Request, terrain saveanalysis.PlanetTerrain) *liquidShore {
	session, _ := ctx.Value(templateSessionKey{}).(*TemplateSession)
	if session == nil || req.pumpSite == nil || terrain.HeightSource != "generated" ||
		terrain.WaterItemID == nil || terrain.WaterHeight == nil || len(terrain.HeightCentimeters) == 0 {
		return nil
	}
	key := liquidShoreKey{
		planet: req.PlanetID, item: *terrain.WaterItemID, level: math.Float64bits(*terrain.WaterHeight),
		precision: terrain.HeightPrecision, heightLen: len(terrain.HeightCentimeters), modLen: len(terrain.ModData),
		heights: &terrain.HeightCentimeters[0],
	}
	if len(terrain.ModData) > 0 {
		key.modifications = &terrain.ModData[0]
	}
	cache := &session.shores
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if shore := cache.entries[key]; shore != nil {
		return shore
	}
	if len(cache.entries) >= 32 {
		return nil
	}
	if cache.entries == nil {
		cache.entries = make(map[liquidShoreKey]*liquidShore)
	}
	shore := &liquidShore{}
	cache.entries[key] = shore
	return shore
}

// chunk 职责：返回指定段的各格四朝向地形判定；使用：施工搜索只读复用。
// 边界：取消不发布半成品；并行首次访问可重复计算并发布同一结果。
func (shore *liquidShore) chunk(ctx context.Context, req *Request, row, col, width int, latitude, step float64) (*liquidShoreChunk, error) {
	group := col / liquidShoreChunkSize
	key := [2]int{row, group}
	if existing, found := shore.chunks.Load(key); found {
		return existing.(*liquidShoreChunk), nil
	}
	mask := new(liquidShoreChunk)
	start := group * liquidShoreChunkSize
	var probes [len(liquidShoreYaws)]liquidShoreProbes
	for direction, yaw := range liquidShoreYaws {
		probes[direction] = projectLiquidShoreProbes(latitude, yaw)
	}
	for index := start; index < min(width, start+len(mask)); index++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p := Position{Latitude: latitude, Longitude: float64(index) * step}
		for direction, yaw := range liquidShoreYaws {
			if probes[direction].fit(p.Longitude, req.wet) && req.pumpSite(p, yaw) {
				mask[index-start] |= 1 << direction
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	existing, _ := shore.chunks.LoadOrStore(key, mask)
	return existing.(*liquidShoreChunk), nil
}

// liquidShoreProbes 保存一条纬行内的八个原版普通地表探针。下标偶数为陆脚，奇数为取液口。
type liquidShoreProbes [8]Position

// projectLiquidShoreProbes 只复用经度偏移和绝对纬度；初筛取液探针仍在原模型零液位上投影。
func projectLiquidShoreProbes(latitude, yaw float64) (probes liquidShoreProbes) {
	for start, points := range [2][][2]float64{pumpLandOffsets[:], pumpIntakeOffsets[:]} {
		index := start
		surfacePoints(Position{Latitude: latitude}, yaw, 0, points, func(probe Position) bool {
			probes[index] = probe
			index += 2
			return true
		})
	}
	return probes
}

// fit 交替查陆与液，让整段干地或液面在一两个样本内淘汰；仍要求八个探针全部已知且符合。
func (probes *liquidShoreProbes) fit(longitude float64, wet func(Position) (bool, bool)) bool {
	for i, spot := range probes {
		spot.Longitude = longitude + spot.Longitude
		water, known := wet(spot)
		if !known || water != (i%2 != 0) {
			return false
		}
	}
	return true
}

// liquidShoreFits 只判断固定地形，保持四陆点四取水点的检查顺序。
func liquidShoreFits(req *Request, p Position, yaw float64) bool {
	return pumpFits(p, yaw, req.wet) && (req.pumpSite == nil || req.pumpSite(p, yaw))
}
