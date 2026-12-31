package planet

// 职责：从已验证的同档布局保留独立固矿采集带；使用：上一档已通过的充分开发候选。
// 边界：凭证只加速落位，重新检查矿点与运输带；塔位供需、配船和供电按新合同重算。

import (
	"context"
	"errors"
	"math"
	"math/bits"
	"slices"
	"unsafe"

	"DysonSphereBox/helper/blueprint"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// MiningWitness 保存完整验证星球的只读矿路，包含合同矿机与追加矿机。没有存档序列化入口。
type MiningWitness struct {
	identity miningWitnessIdentity
	routes   map[miningWitnessMine][]miningWitnessRoute
}

// RetainedBytes 估算保留只读矿路的内存。使用：施工会话缓存的配额；边界：计入切片容量与保守的映射开销，不读取布局以外的对象。
func (w *MiningWitness) RetainedBytes() int {
	if w == nil {
		return 0
	}
	// 映射按键值负载的两倍计费，再为小映射预留头部和桶余量。
	const mapPair = int(unsafe.Sizeof(miningWitnessMine{})) + int(unsafe.Sizeof([]miningWitnessRoute{}))
	size := int(unsafe.Sizeof(*w)) + len(w.identity.snapshotID) + len(w.identity.foundation) + 256 + 2*len(w.routes)*mapPair
	for _, routes := range w.routes {
		size += cap(routes) * int(unsafe.Sizeof(miningWitnessRoute{}))
		for _, route := range routes {
			size += cap(route.veins)*int(unsafe.Sizeof(int64(0))) + cap(route.objects)*int(unsafe.Sizeof(Object{}))
			for _, object := range route.objects {
				building := object.Building
				size += cap(building.Parameters)*int(unsafe.Sizeof(int32(0))) + cap(building.RawTail)
				size += len(object.Module) + len(building.RecordLayout) + len(building.Content)
			}
		}
	}
	return size
}

// miningWitnessIdentity 封存不会随着合同需求改变的地形及设施设置。
type miningWitnessIdentity struct {
	snapshotID, foundation string
	planetID, tick         int64
	belt                   int
	warpers, multiBelt     bool
}

// miningWitnessMine 保留对应矿种和真实设备倍率。
type miningWitnessMine struct {
	item, facility int
	speed, setting float64
}

// miningWitnessRoute 职责：冻结完整矿路与验证矿点；使用：跨合同回放；边界：端口按原值核对，直属塔供需按新合同重建。
type miningWitnessRoute struct {
	frozenMineObjects
	veins []int64
	rate  float64
}

// miningWitnessControl 允许启用捕获，但只在提供上一档凭证时尝试回放。
type miningWitnessControl struct{ prior *MiningWitness }
type miningWitnessContextKey struct{}
type miningWitnessReplayKey struct{}
type miningWitnessUsedKey struct{}

// WithMiningWitness 设置本次星球的上一档已核验矿路。传 nil 只启用捕获。
func WithMiningWitness(ctx context.Context, prior *MiningWitness) context.Context {
	return context.WithValue(ctx, miningWitnessContextKey{}, miningWitnessControl{prior})
}

// MiningWitness 返回该结果已经过完整施工核验的不可变矿区凭证。
func (result ProductionResult) MiningWitness() *MiningWitness {
	return result.miningWitness
}

// miningWitnessIdentityFor 按当前星球输入匹配原始布局的不可变条件。
func miningWitnessIdentityFor(input ProductionRequest) miningWitnessIdentity {
	return miningWitnessIdentity{snapshotID: input.Resources.SHA256, planetID: input.Plan.PlanetID, tick: input.Resources.Tick,
		foundation: input.Options.Foundation, belt: input.Options.Setting.BeltLv, warpers: input.Options.Setting.RequestStationWarpers,
		multiBelt: input.Options.multiBeltMining && hasLargeMining(input.Plan.Mines)}
}

// hasLargeMining 只在合同包含大型采矿机时区分多带策略，普通矿机布局不会受该选项影响。
func hasLargeMining(mines []industryplan.Mine) bool {
	return slices.ContainsFunc(mines, func(mine industryplan.Mine) bool { return mine.FacilityID == 2316 })
}

// miningWitnessKeyFor 保持与原采矿入口相同的设备及速度默认值。
func miningWitnessKeyFor(mine industryplan.Mine) miningWitnessMine {
	if mine.SpeedMultiplier == 0 {
		mine.SpeedMultiplier = 1
	}
	if mine.FacilityMultiplier == 0 {
		mine.FacilityMultiplier = 1
	}
	return miningWitnessMine{mine.ItemID, mine.FacilityID, mine.SpeedMultiplier, mine.FacilityMultiplier}
}

// captureMiningWitness 只保留可独立搬入新施工顺序的完整固矿接驳线路。
func captureMiningWitness(ctx context.Context, input ProductionRequest, request Request, mining []MiningCoverage) *MiningWitness {
	if _, enabled := ctx.Value(miningWitnessContextKey{}).(miningWitnessControl); !enabled || input.Resources.SHA256 == "" {
		return nil
	}
	mineKeys := make(map[[2]int]miningWitnessMine)
	for _, mine := range input.Plan.Mines {
		mineKeys[[2]int{mine.ItemID, mine.FacilityID}] = miningWitnessKeyFor(mine)
	}
	witness := &MiningWitness{identity: miningWitnessIdentityFor(input), routes: make(map[miningWitnessMine][]miningWitnessRoute)}
	for _, row := range mining {
		if row.FacilityID != 2301 && row.FacilityID != 2316 {
			continue
		}
		key, found := mineKeys[[2]int{row.ItemID, row.FacilityID}]
		start := row.BuildingIndex
		if !found || start < 0 || start+2 >= len(request.Objects) || row.RatePerMinute <= 0 || len(row.VeinIDs) == 0 {
			continue
		}
		miner, tower := request.Objects[start], request.Objects[start+1]
		if int(miner.Building.ItemID) != row.FacilityID || miner.Item != row.ItemID || tower.Building.ItemID != 2104 {
			continue
		}
		belts, ok := scanMiningWitnessBelts(request.Objects[start:])
		if !ok || !belts.matchPorts(miner.Building, tower.Building) || !witness.identity.multiBelt && bits.OnesCount16(belts.stationSlots) != 1 ||
			math.Abs(belts.rate(key, len(row.VeinIDs))-row.RatePerMinute) > 1e-6 {
			continue
		}
		witness.routes[key] = append(witness.routes[key], miningWitnessRoute{freezeMineObjects(request.Objects[start : start+belts.end]), slices.Clone(row.VeinIDs), row.RatePerMinute})
	}
	if len(witness.routes) == 0 {
		return nil
	}
	return witness
}

// miningWitnessBelts 核对一个矿机和一座接驳塔之间的独立同级输送带。
type miningWitnessBelts struct {
	end, level   int
	stationSlots uint16
	sourceSlots  uint8
}

// scanMiningWitnessBelts 按实体顺序还原完整的中心带及侧带，不把未接塔的残带计入能力。
func scanMiningWitnessBelts(objects []Object) (belts miningWitnessBelts, ok bool) {
	if len(objects) < 3 {
		return belts, false
	}
	miner, tower := objects[0].Building, objects[1].Building
	outputs := 1
	if miner.ItemID == 2316 {
		outputs = 3
	} else if miner.ItemID != 2301 {
		return belts, false
	}
	if tower.ItemID != 2104 || miner.Index < 0 || tower.Index < 0 || miner.Index == tower.Index {
		return belts, false
	}
	belts.end = 2
	belts.level = int(objects[2].Building.ItemID) - 2000
	if _, err := transport.BeltCapacityPerMinute(belts.level); err != nil {
		return belts, false
	}
	for belts.end < len(objects) && objects[belts.end].Building.InputObjIdx == miner.Index {
		slot := int(objects[belts.end].Building.InputFromSlot)
		if slot < 0 || slot >= outputs || belts.sourceSlots&(1<<slot) != 0 {
			return belts, false
		}
		belts.sourceSlots |= 1 << slot
		for {
			belt := &objects[belts.end].Building
			if belt.ItemID != int16(2000+belts.level) || belt.Index == miner.Index || belt.Index == tower.Index {
				return belts, false
			}
			belts.end++
			if belt.OutputObjIdx == tower.Index {
				to := int(belt.OutputToSlot)
				if to < 0 || to >= 12 || belts.stationSlots&(1<<to) != 0 {
					return belts, false
				}
				belts.stationSlots |= 1 << to
				break
			}
			if belts.end >= len(objects) || belt.OutputObjIdx != objects[belts.end].Building.Index {
				return belts, false
			}
			incoming := objects[belts.end].Building.InputObjIdx
			if incoming != -1 && incoming != belt.Index {
				return belts, false
			}
		}
	}
	return belts, belts.stationSlots != 0
}

// matchPorts 核对已配置的出口及塔输入全部由实际带路连接，不把禁用端口或残缺路径计入凭证。
func (belts miningWitnessBelts) matchPorts(miner, tower blueprint.Building) bool {
	if miner.ItemID == 2316 {
		for slot := range 3 {
			i := 192 + slot*4
			want := belts.sourceSlots&(1<<slot) != 0
			if i+1 >= len(miner.Parameters) || (miner.Parameters[i] == 1) != want || want && miner.Parameters[i+1] != 1 {
				return false
			}
		}
	}
	for slot := range 12 {
		i := 192 + slot*4
		if i >= len(tower.Parameters) || (tower.Parameters[i] == 2) != (belts.stationSlots&(1<<slot) != 0) {
			return false
		}
	}
	return true
}

// rate 严格受实际接通带数与已核对矿点产量共同限制。
func (belts miningWitnessBelts) rate(key miningWitnessMine, count int) float64 {
	perBelt, _ := transport.BeltCapacityPerMinute(belts.level)
	return min(perBelt*float64(bits.OnesCount16(belts.stationSlots)), float64(count)*industryplan.SolidMiningRate(key.facility, key.speed, key.setting))
}

// miningWitnessReplay 是一次独立试排的游标；不得写入已经核验的共享凭证。
type miningWitnessReplay struct {
	witness *MiningWitness
	next    map[miningWitnessMine]int
}

// errMiningWitnessMiss 仅让调用方尝试原选址，不能作为资源缺口或速率上界。
var errMiningWitnessMiss = errors.New("上一档矿区未通过本档回放")

// startMiningWitness 先检查整份新固矿合同是否落在凭证能力内，减少本不可能完成的重放。
func startMiningWitness(ctx context.Context, input ProductionRequest) *miningWitnessReplay {
	control, _ := ctx.Value(miningWitnessContextKey{}).(miningWitnessControl)
	if input.Options.reverseMineHeading || control.prior == nil || control.prior.identity != miningWitnessIdentityFor(input) {
		return nil
	}
	demand := make(map[miningWitnessMine]float64)
	for _, mine := range input.Plan.Mines {
		if mine.FacilityID == 2301 || mine.FacilityID == 2316 {
			demand[miningWitnessKeyFor(mine)] += mine.RatePerMinute
		}
	}
	if len(demand) == 0 {
		return nil
	}
	for key, needed := range demand {
		for _, route := range control.prior.routes[key] {
			needed -= route.rate
		}
		if needed > 1e-6 {
			return nil
		}
	}
	return &miningWitnessReplay{witness: control.prior, next: make(map[miningWitnessMine]int)}
}

// take 重验下一条矿路的覆盖与障碍，重绑内部连接编号并重建新合同塔设置。
func (replay *miningWitnessReplay) take(ctx context.Context, req *Request, input ProductionRequest, mine industryplan.Mine, points []veinPoint, neighborhoods veinNeighborhoods, surface *minerSurface, catalog *placement.Catalog, exporting bool) ([]Object, []int, float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, 0, err
	}
	key := miningWitnessKeyFor(mine)
	at := replay.next[key]
	if at >= len(replay.witness.routes[key]) {
		return nil, nil, 0, errMiningWitnessMiss
	}
	previous := replay.witness.routes[key][at]
	belts, ok := scanMiningWitnessBelts(previous.objects)
	if !ok || belts.end != len(previous.objects) || !belts.matchPorts(previous.objects[0].Building, previous.objects[1].Building) ||
		!input.Options.multiBeltMining && bits.OnesCount16(belts.stationSlots) != 1 {
		return nil, nil, 0, errMiningWitnessMiss
	}
	// 覆盖、地形与沿线冲突检查只读凭证，全部通过后再复制可变记录。
	miner := previous.objects[0]
	large := mine.FacilityID == 2316
	shapes, err := catalog.Shapes(miner.Building.ItemID, miner.Building.ModelIndex)
	center, pointErr := world(miner.First)
	yaw := float64(miner.Building.Yaw)
	if err != nil || pointErr != nil || minerOverlapsVein(miner.First, center, yaw, shapes, points, neighborhoods, recordRadius(catalog, miner.Building)+1.5) {
		return nil, nil, 0, errMiningWitnessMiss
	}
	owners := uint8(industryplan.MaxOrdinaryMinersPerVein)
	if large {
		owners = 1
	}
	ids := minerCoverage(miner.First, center, yaw, large, mine.ItemID, points, neighborhoods, owners)
	if len(ids) == 0 || len(ids) != len(previous.veins) ||
		!stableMinerCoverage(miner.First, center, yaw, large, ids, points, neighborhoods, 0) {
		return nil, nil, 0, errMiningWitnessMiss
	}
	for i, id := range ids {
		if points[id].id != previous.veins[i] {
			return nil, nil, 0, errMiningWitnessMiss
		}
	}
	rate := belts.rate(key, len(ids))
	if math.Abs(rate-previous.rate) > 1e-6 {
		return nil, nil, 0, errMiningWitnessMiss
	}
	for i, obj := range previous.objects {
		if err := ctx.Err(); err != nil {
			return nil, nil, 0, err
		}
		pt, err := world(obj.First)
		radius := recordRadius(catalog, obj.Building)
		if i <= 1 {
			radius = groundRadius(catalog, obj.Building)
		}
		if err != nil || surface.occupied.conflicts(pt, radius) ||
			(i == 1 || i == 0 && large) && surface.occupied.stationConflict(pt, obj.Building.ItemID) ||
			i == 1 && surface.minerals.conflicts(pt, radius) ||
			i >= 2 && surface.minerals.conflicts(pt, .45) {
			return nil, nil, 0, errMiningWitnessMiss
		}
		if i == 1 && !large && buildcore.PlanetStaticOverlap(catalog, miner.Building, obj.Building, center, pt) {
			return nil, nil, 0, errMiningWitnessMiss
		}
	}
	if req.terrainConflict(previous.objects, catalog) || surface.occupied.surfaceRouteConflict(previous.objects, catalog) >= 0 {
		return nil, nil, 0, errMiningWitnessMiss
	}
	number := surface.nextIndex
	offsets := make(map[int32]int32, len(previous.objects))
	for i, obj := range previous.objects {
		if _, exists := offsets[obj.Building.Index]; exists {
			return nil, nil, 0, errMiningWitnessMiss
		}
		offsets[obj.Building.Index] = number + int32(i)
	}
	layout := slices.Clone(previous.objects)
	for i := range layout {
		b := &layout[i].Building
		for _, ref := range []*int32{&b.InputObjIdx, &b.OutputObjIdx} {
			if *ref >= 0 {
				mapped, valid := offsets[*ref]
				if !valid {
					return nil, nil, 0, errMiningWitnessMiss
				}
				*ref = mapped
			}
		}
		b.Index = number + int32(i)
		b.RawTail = slices.Clone(b.RawTail)
		if i != 1 { // 直属塔的整张参数表在下方按本次供需及已核验的带路重建。
			b.Parameters = previous.cloneParameters(i)
		}
	}
	remote := 0
	if exporting {
		remote = 1
	}
	parameters := stationObject(number+1, layout[1].First, mine.ItemID, 1, remote, input.Options.Setting.RequestStationWarpers).Building.Parameters
	for slot := range 12 {
		if belts.stationSlots&(1<<slot) != 0 {
			parameters[192+slot*4] = 2
		}
	}
	layout[1].Building.Parameters = parameters // 保留塔的真实端点、朝向及重编后的原版编号。
	replay.next[key]++
	return layout, ids, rate, nil
}

// tryMiningWitness 使用独立施工副本试排整份采矿合同；出现新矿种或几何、速率失败时丢弃全部副本。
func tryMiningWitness(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog) (industryplan.PlanetActual, []MiningCoverage, bool) {
	replay := startMiningWitness(ctx, input)
	if replay == nil || len(req.Objects) != 0 || len(req.exportFeeds) != 0 {
		return industryplan.PlanetActual{}, nil, false
	}
	trial := *req
	var actual industryplan.PlanetActual
	var coverage []MiningCoverage
	if err := appendMining(context.WithValue(ctx, miningWitnessReplayKey{}, replay), &trial, input, &actual, &coverage, catalog); err != nil {
		return industryplan.PlanetActual{}, nil, false
	}
	*req = trial
	if used, _ := ctx.Value(miningWitnessUsedKey{}).(*bool); used != nil {
		*used = true
	}
	return actual, coverage, true
}

// witnessMiningNeighborhoods 保持相同的矿体碰撞搜索范围；大型矿机仍扩充邻域。
func witnessMiningNeighborhoods(points []veinPoint, mines []industryplan.Mine, catalog *placement.Catalog) veinNeighborhoods {
	reach := float64(minerScanRadius)
	if hasLargeMining(mines) {
		reach = max(reach, recordRadius(catalog, blueprint.Building{ItemID: 2316, ModelIndex: 256})+2)
	}
	return indexVeinNeighborhoods(points, reach)
}
