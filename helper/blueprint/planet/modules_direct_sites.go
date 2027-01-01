package planet

// 文件职责：记住同一存档、模板和实际占地下已排除的格与已通过的落点，供运输或电力调整后重新装配。

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"hash"
	"math"
	"sync"
	"sync/atomic"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/saveanalysis"
)

// placeDirectShapes 首选已穷尽可用纬行时才读取并试放一次备用。超时或成功都直接交回该轮结果。
func placeDirectShapes(ctx context.Context, primary moduleTemplate, place func(moduleTemplate, bool) ([]Object, bool)) ([]Object, moduleTemplate) {
	objects, exhausted := place(primary, false)
	if len(objects) == 0 && exhausted && primary.alternative != nil && ctx.Err() == nil {
		other := primary.alternative(ctx)
		if other.generated.SurfacePlan != nil {
			if objects, _ := place(other, true); len(objects) > 0 {
				return objects, other
			}
		}
	}
	return objects, primary
}

type directSiteKey struct {
	planetID int64
	// 同一任务的不可变模板。即使两次生成输入相同，实际形状不同也不共享记录。
	first      *blueprint.Building
	block      int // 同一模板可在本星重复使用，各工区保留自己的搜索起点。
	blockID    string
	reverse    bool // 正反矿路可能改变前置占地，各留一次记录，不互相覆盖。
	repairPole bool // 前一轮不能移杆时排除的区域，本轮具备电网后可能可用。
}

type directSitePrefix struct {
	snapshot, gameVersion, name string
	tick                        int64
	occupancy                   [sha256.Size]byte
	startRow, startX            int
	row, x                      int
	last                        error     // 跳过已经穷尽的位置时保留原来的几何诊断。
	recheckAt                   *Position // 随退件保存，防止续扫时丢失原序重验的锚点。
	placedAt                    Position
	placed                      bool
	outOfOrder                  bool
	published                   *atomic.Bool // 仅跨占地提示须等待本轮工区试摆正常结束。
	// 待发布前缀可供精确续查，但在中断时不能遮掉先前已发布的提示。仅拷贝坐标，不串联历史前缀。
	priorHint Position
	hasPrior  bool
}

// hint 只给同轮试摆开放待发布坐标。正常完成的试摆仍按原规则替换旧提示，包括穷尽后不再推荐落点。
func (p *directSitePrefix) hint(local *atomic.Bool) (Position, bool) {
	if p.published == nil || p.published == local || p.published.Load() {
		return p.placedAt, p.placed
	}
	return p.priorHint, p.hasPrior
}

// resumeModuleSite 复用同一工区、占地和搜索起点的成功落点，或续查此前排除的纬行。每个实际形状保留最近一次记录。
func resumeModuleSite(cache *sync.Map, req Request, resources saveanalysis.PlanetResourceDetail, template moduleTemplate, block int, blockIDs []string, cursor *moduleSiteCursor, reverse bool) func(bool) {
	if resources.SHA256 == "" || cursor.exhausted || len(template.document.Buildings) == 0 {
		return nil
	}
	cursor.preferred, cursor.outOfOrder = nil, false
	key := directSiteKey{planetID: req.PlanetID, first: &template.document.Buildings[0], block: block, reverse: reverse, repairPole: req.projectedPoleRepair}
	if block >= 0 && block < len(blockIDs) && blockIDs[block] != "" {
		// 燃料和扩产会在先行配方中增加块，本工区仍按配方和块序号找回原落点。
		key.block, key.blockID = 0, blockIDs[block]
	}
	prefix := directSitePrefix{snapshot: resources.SHA256, gameVersion: req.GameVersion, name: req.Name, tick: resources.Tick, startRow: cursor.row, startX: cursor.x}
	if req.manufacturingOccupancy != nil {
		prefix.published = req.manufacturingOccupancy.published
	}
	sameSource := func(old directSitePrefix) bool {
		return old.snapshot == prefix.snapshot && old.tick == prefix.tick && old.gameVersion == prefix.gameVersion && old.name == prefix.name
	}
	var hashed bool
	value, found := cache.Load(key)
	if !found {
		// 首次尝试另一出矿方向时仍可使用旧提示，只有实际占地相同才续查原前缀。
		other := key
		other.reverse = !reverse
		value, found = cache.Load(other)
	}
	if found {
		old := value.(directSitePrefix)
		if sameSource(old) {
			if preferred, ok := old.hint(prefix.published); ok {
				cursor.preferred = &preferred
			}
			if old.startRow == prefix.startRow && old.startX == prefix.startX {
				prefix.occupancy, hashed = directSiteOccupancy(req), true
				if old.occupancy == prefix.occupancy {
					cursor.row, cursor.x, cursor.last = old.row, old.x, old.last
					cursor.recheckAt = old.recheckAt
					cursor.placedAt, cursor.certified = old.placedAt, old.placed
					cursor.outOfOrder = old.outOfOrder
					cursor.preferred = nil
				}
			}
		}
	}
	// 重排可以读取正常落点并复核撞对，但不能发布有额外排除条件的搜索前缀。
	if req.avoidFinalBelt != nil || req.avoidFinalPole != nil {
		return nil
	}
	return func(placed bool) {
		// 直连和独立块共用此出口。原模板只有锚点，不能重现移杆后的实体。
		if cursor.shiftedPole || !placed && cursor.row <= prefix.startRow {
			return
		}
		if !hashed {
			prefix.occupancy = directSiteOccupancy(req)
		}
		prefix.row, prefix.x, prefix.last = cursor.row, cursor.x, cursor.last
		prefix.recheckAt = cursor.recheckAt
		if placed {
			// 下次从同一格投影独立的实体及参数，运输端口由当前合同重新分配。
			prefix.outOfOrder = cursor.outOfOrder
			if !cursor.outOfOrder {
				prefix.x -= moduleLongitudeStride
			}
			prefix.placedAt, prefix.placed = cursor.placedAt, true
		}
		if prefix.published != nil {
			// 试摆期间旧记录可能已完成发布，写入时再取一次。首次反向试摆可沿用原来可见的正向提示。
			previous, ok := cache.Load(key)
			if !ok {
				previous, ok = value, found
			}
			if ok {
				old := previous.(directSitePrefix)
				if sameSource(old) {
					prefix.priorHint, prefix.hasPrior = old.hint(nil)
				}
			}
		}
		cache.Store(key, prefix)
	}
}

type manufacturingOccupancy struct {
	hash      hash.Hash
	objects   int
	published *atomic.Bool
}

// directSiteOccupancy 按顺序登记存档障碍及前序工区双端点，追加工区只散列新增实体。单独调用时从零计算。
func directSiteOccupancy(req Request) [sha256.Size]byte {
	state := req.manufacturingOccupancy
	if state == nil {
		state = &manufacturingOccupancy{}
	}
	fresh := state.hash == nil || state.objects > len(req.Objects)
	if fresh {
		state.hash, state.objects = sha256.New(), 0
	}
	h := state.hash
	var word [8]byte
	write := func(value uint64) {
		binary.LittleEndian.PutUint64(word[:], value)
		h.Write(word[:])
	}
	position := func(p Position) {
		write(math.Float64bits(p.Longitude))
		write(math.Float64bits(p.Latitude))
		write(math.Float64bits(p.Height))
	}
	if fresh {
		for _, obstacles := range [][]Obstacle{req.Obstacles, req.minerals} {
			write(uint64(len(obstacles)))
			for _, obstacle := range obstacles {
				position(obstacle.Position)
				write(math.Float64bits(obstacle.Radius))
				flags := uint64(uint16(obstacle.stationItem)) | uint64(uint16(obstacle.plannedPowerItem))<<18
				if obstacle.surfaceOnly {
					flags |= 1 << 16
				}
				if obstacle.plannedStation {
					flags |= 1 << 17
				}
				if obstacle.beltEnd != nil {
					flags |= 1 << 34
				}
				write(flags)
				if obstacle.beltEnd != nil {
					for _, coordinate := range *obstacle.beltEnd {
						write(math.Float64bits(coordinate))
					}
				}
			}
		}
	}
	for _, obj := range req.Objects[state.objects:] {
		write(uint64(uint16(obj.Building.ItemID))<<16 | uint64(uint16(obj.Building.ModelIndex)))
		position(obj.First)
		position(obj.Second)
	}
	state.objects = len(req.Objects)
	return [sha256.Size]byte(h.Sum(nil))
}
