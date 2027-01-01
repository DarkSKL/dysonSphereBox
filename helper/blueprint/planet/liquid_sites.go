package planet

// 职责：缓存同档泵位与朝向的只读地形判定；使用：从岸线游标按段取用。
// 边界：矿点、实体、运输和候选预算每次仍由施工请求检查。

import (
	"context"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"DysonSphereBox/helper/saveanalysis"
)

// liquidShoreYaws 保留同一格四个方向的搜索优先级。
var liquidShoreYaws = [...]float64{90, -90, 0, 180}

// liquidShoreChunkSize 保证冷访问至多额外检查一小段地形。
const liquidShoreChunkSize = 64

// liquidShoreRows 职责：限定原版赤道起南北交替的岸线范围。使用：搜索和缓存共用。边界：极区仍不扩大搜索范围。
const liquidShoreRows = 471

// liquidShorePlanetLimit 职责：限制选档期间保留的星球数量。使用：只读岸线索引。边界：达上限后仍按段实查。
const liquidShorePlanetLimit = 64

// liquidShorePayloadLimit 职责：限制选档内全部行索引和非空掩码的总开销。使用：首次发布前预留。
// 边界：另有最多 64 份固定行头和快照引用，地形数组由当前选档只读共享，不为岸线复制。
const liquidShorePayloadLimit = 16 << 20

// liquidShoreCache 在选档期持有有界的只读岸线数据。
type liquidShoreCache struct {
	mu      sync.Mutex
	entries map[liquidShoreKey]*liquidShore
	payload atomic.Int64 // 共享行索引和掩码的保守字节数，随选档释放。
	helpers atomic.Int32 // 同一存档所有施工星共享的额外地形查询工位。
}

// liquidShoreKey 用共享只读详情数组身份、液种与液位区分地形。指针随键存活，防止地址被重新分配。
type liquidShoreKey struct {
	planet, item                 int64
	level                        uint64
	precision, heightLen, modLen int
	heights                      *uint16
	modifications                *byte
	reform                       bool // 铺地时陆脚额外检查整平下界，不能复用原始岸线判定。
}

// liquidShore 职责：按纬行保存已完整检查的地形片段。使用：同档同星泵位复用。
// 边界：每行仅分配实际经向格数所需的指针，多个读者共用只读结果，锁外进行地形计算。
type liquidShore struct {
	mu      sync.Mutex
	rows    [liquidShoreRows][]*liquidShoreChunk
	payload *atomic.Int64 // 一档多星共享配额，临时段不参与。
	helpers *atomic.Int32
}

// liquidShoreChunk 按格号记录四个方向的地形判定。
type liquidShoreChunk [liquidShoreChunkSize]uint8

// uncachedLiquidShore 职责：标识超额星球。使用：沿用预投影而不持有索引。边界：禁止在该实例上发布片段。
var uncachedLiquidShore = &liquidShore{}

// emptyLiquidShoreChunk 职责：共享全部朝向均不可用的地形片段。使用：跳过已证明无岸线的整段。边界：发布后只读。
var emptyLiquidShoreChunk liquidShoreChunk

// cachedLiquidShore 职责：定位共享地形缓存；使用：真实资源详情和地形判定回调。
// 边界：无共享地形或无选档上下文时按原版逐点检查，选档额度用尽时仍可逐段即时筛选。
func cachedLiquidShore(ctx context.Context, req Request, terrain saveanalysis.PlanetTerrain) *liquidShore {
	session, _ := ctx.Value(templateSessionKey{}).(*TemplateSession)
	if session == nil || req.pumpSite == nil || terrain.HeightSource != "generated" ||
		terrain.WaterItemID == nil || terrain.WaterHeight == nil || len(terrain.HeightCentimeters) == 0 {
		return nil
	}
	key := liquidShoreKey{
		planet: req.PlanetID, item: *terrain.WaterItemID, level: math.Float64bits(*terrain.WaterHeight),
		precision: terrain.HeightPrecision, heightLen: len(terrain.HeightCentimeters), modLen: len(terrain.ModData),
		heights: &terrain.HeightCentimeters[0], reform: req.plansFoundation(),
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
	if len(cache.entries) >= liquidShorePlanetLimit {
		return uncachedLiquidShore
	}
	if cache.entries == nil {
		cache.entries = make(map[liquidShoreKey]*liquidShore)
	}
	shore := &liquidShore{payload: &cache.payload, helpers: &cache.helpers}
	cache.entries[key] = shore
	return shore
}

// coldRow 职责：并行预查尚未访问过的一整行地形。使用：矿源预检已连续扫过多行时调用。
// 边界：不申请额外施工工位，不并发改动实体。已有片段或同档工位繁忙时仍逐段搜索。
func (shore *liquidShore) coldRow(ctx context.Context, req *Request, row, width int, latitude, step float64) ([]*liquidShoreChunk, error) {
	if shore == nil || shore.helpers == nil {
		return nil, nil
	}
	groups := (width + liquidShoreChunkSize - 1) / liquidShoreChunkSize
	if groups < 3 || shore.lookup(row, 0) != nil {
		return nil, nil
	}
	limit := int32(min(5, runtime.GOMAXPROCS(0)/2, groups-1))
	for {
		busy := shore.helpers.Load()
		if busy >= limit {
			return nil, nil
		}
		if shore.helpers.CompareAndSwap(busy, limit) {
			defer shore.helpers.Add(busy - limit)
			limit -= busy
			break
		}
	}
	masks := make([]*liquidShoreChunk, groups)
	var next atomic.Int32
	scan := func() {
		for ctx.Err() == nil {
			group := int(next.Add(1)) - 1
			if group >= groups {
				break
			}
			// chunk 仅在上下文取消时返回错误，退出后统一向上层传递。
			masks[group], _ = shore.chunk(ctx, req, row, group*liquidShoreChunkSize, width, latitude, step)
		}
	}
	var workers sync.WaitGroup
	for range limit {
		workers.Add(1)
		go func() {
			defer workers.Done()
			scan()
		}()
	}
	scan()
	workers.Wait()
	return masks, ctx.Err()
}

// lookup 职责：读取已完成的只读掩码。使用：同一纬行的后续搜索。边界：空段与尚未查过的段分别返回共享空掩码和 nil。
func (shore *liquidShore) lookup(row, group int) *liquidShoreChunk {
	if shore == uncachedLiquidShore {
		return nil
	}
	shore.mu.Lock()
	defer shore.mu.Unlock()
	if group >= len(shore.rows[row]) {
		return nil
	}
	return shore.rows[row][group]
}

// publish 职责：按需登记一段地形的只读结果。使用：完整计算且未取消后。边界：同一纬行经向宽度固定，并发只采用第一份完整结果。
func (shore *liquidShore) publish(row, group, width int, mask liquidShoreChunk) *liquidShoreChunk {
	result := &emptyLiquidShoreChunk
	if mask != emptyLiquidShoreChunk {
		result = new(liquidShoreChunk)
		*result = mask
	}
	if shore == uncachedLiquidShore {
		return result
	}
	shore.mu.Lock()
	defer shore.mu.Unlock()
	groups := (width + liquidShoreChunkSize - 1) / liquidShoreChunkSize
	if previous := shore.rows[row]; previous != nil {
		if len(previous) != groups {
			return result
		}
		if previous[group] != nil {
			return previous[group]
		}
	}
	var bytes int64
	if shore.rows[row] == nil {
		// 每槽按两倍 64 位指针预留，包含分配器对小行的取整。
		bytes = int64(groups) * 16
	}
	if result != &emptyLiquidShoreChunk {
		bytes += liquidShoreChunkSize
	}
	if shore.payload != nil && bytes > 0 {
		for {
			used := shore.payload.Load()
			if used+bytes > liquidShorePayloadLimit {
				return result
			}
			if shore.payload.CompareAndSwap(used, used+bytes) {
				break
			}
		}
	}
	if shore.rows[row] == nil {
		shore.rows[row] = make([]*liquidShoreChunk, groups)
	}
	shore.rows[row][group] = result
	return result
}

// chunk 职责：返回指定段的各格四朝向地形判定；使用：施工搜索只读复用。
// 边界：取消不发布半成品；并行首次访问可重复计算并发布同一结果。
func (shore *liquidShore) chunk(ctx context.Context, req *Request, row, col, width int, latitude, step float64) (*liquidShoreChunk, error) {
	group := col / liquidShoreChunkSize
	if existing := shore.lookup(row, group); existing != nil {
		return existing, nil
	}
	var mask liquidShoreChunk
	start := group * liquidShoreChunkSize
	var probes [len(liquidShoreYaws)]liquidShoreProbes
	var first [len(liquidShoreYaws)]int
	for direction, yaw := range liquidShoreYaws {
		probes[direction] = projectLiquidShoreProbes(latitude, yaw)
	}
	for index := start; index < min(width, start+len(mask)); index++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p := Position{Latitude: latitude, Longitude: float64(index) * step}
		for direction, yaw := range liquidShoreYaws {
			if probes[direction].fit(p.Longitude, req.wet, &first[direction]) && req.pumpSite(p, yaw) {
				mask[index-start] |= 1 << direction
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return shore.publish(row, group, width, mask), nil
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

// fit 职责：在相邻格优先复查上次失败的探针。使用：连续干地优先查取液口，连续液面优先查陆脚。
// 边界：只调整当前朝向内八点合取判定的起点，绝不复用相邻格的高度，每个送入精检的位姿仍须通过全部八点。
func (probes *liquidShoreProbes) fit(longitude float64, wet func(Position) (bool, bool), first *int) bool {
	for offset := range probes {
		i := (*first + offset) % len(probes)
		spot := probes[i]
		spot.Longitude = longitude + spot.Longitude
		water, known := wet(spot)
		if !known || water != (i%2 != 0) {
			*first = i
			return false
		}
	}
	return true
}

// liquidShoreFits 只判断固定地形，保持四陆点四取水点的检查顺序。
func liquidShoreFits(req *Request, p Position, yaw float64) bool {
	return pumpFits(p, yaw, req.wet) && (req.pumpSite == nil || req.pumpSite(p, yaw))
}
