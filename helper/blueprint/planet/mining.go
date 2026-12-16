package planet

// 文件职责：按真实矿点和原版矿机扫描形状装配矿区；使用：单星生产规划；边界：不推测矿点、油田速率或科技倍率。

import (
	"context"
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// veinPoint 职责：关联存档矿点与世界坐标；使用：计算覆盖和互斥；边界：油型矿点单独处理。
type veinPoint struct {
	id, item, kind int64
	p              Position
	v              placement.Vector
	colliderCenter placement.Vector
	pavedCenter    placement.Vector
	colliderRadius float64
	occupied       bool
	newMiners      uint8 // 仅登记本张图已放下的普通矿机，已有矿机、油井与大型矿机点仍由 occupied 独占。
	rate           float64
	amount         int64
}

// veinNeighborhoods 按采矿扇区与建造盒的最大半径登记矿石和油井，索引保持原矿点顺序。
// 200 米星球的局部坐标不会跨压缩体素键的 256 格周期，命中后仍执行原距离和几何检查。
type veinNeighborhoods map[uint32][]int

const minerScanRadius = 12

// smallMinerProjectionGuard 职责：标出整星 Area 的 float32 编码和粘贴投影可能影响的矿点；
// 使用：终版复核及已知投影失败时的本星重新选址。边界：初次选址仍用原版扇区。
// 200 米球面上，经度量化及多纬带的逐级舍入会移动矿机。真实 3802 星曾因 0.185 毫米移动丢失矿点。
const smallMinerProjectionGuard = .001

// reformedVeinDepth 为原版铺地后露出固矿原点低于改造地表的距离，单位为米。
const reformedVeinDepth = .13

// veinCollider 返回原版矿物碰撞球沿星面法向的位移与球半径，单位为游戏米。
func veinCollider(kind int64) (lift, radius float64) {
	if kind == 7 {
		return -.35, 1.5
	}
	return .4, .5
}

// indexVeinNeighborhoods 仅按固定坐标缩小原版扫描范围，使用矿点编号回查本轮最新的矿机占用。
func indexVeinNeighborhoods(points []veinPoint, radius float64) veinNeighborhoods {
	index := make(veinNeighborhoods)
	for i := range points {
		v := &points[i]
		for x := obstacleCell(v.v[0] - radius); x <= obstacleCell(v.v[0]+radius); x++ {
			for y := obstacleCell(v.v[1] - radius); y <= obstacleCell(v.v[1]+radius); y++ {
				for z := obstacleCell(v.v[2] - radius); z <= obstacleCell(v.v[2]+radius); z++ {
					key := obstacleCellKey(x, y, z)
					index[key] = append(index[key], i)
				}
			}
		}
	}
	return index
}

// MiningCoverage 职责：记录已建矿机与真实矿点及有效能力；使用：施工清单；边界：速率受基础采矿及带容量共同约束。
type MiningCoverage struct {
	// ItemID/FacilityID 职责：标识采出物及采集设备；使用：与规划对拍；边界：原版物品号。
	ItemID, FacilityID int
	// BuildingIndex 职责：定位最终蓝图记录；使用：游戏施工和诊断；边界：为最终建筑编号。
	BuildingIndex int
	// Position 职责：原版矿机真实落点；使用：核对矿区；边界：经纬弧度。
	Position Position
	// VeinIDs 职责：保存覆盖的存档矿点；使用：独立核对；边界：同星球同快照。
	VeinIDs []int64
	// RatePerMinute 职责：记录矿机与接驳带联合额定能力；使用：产量检查；边界：基础科技条件。
	RatePerMinute float64
	// CoveredItems 职责：汇总实际覆盖的有限固矿剩余件数；使用：施工清单；边界：无限矿、油井与液体为 nil。
	CoveredItems *int64
	// NewCoveredItems 供整星按唯一矿点累计储量；本机原始覆盖仍完整记录在 VeinIDs 与 CoveredItems。
	NewCoveredItems int64
	// ReserveStorage 只记录订单外独立接驳塔中可用的本物品库存格，零表示属于原订单。
	ReserveStorage int
}

// placeMining 职责：完成整份采集合同；使用：在首个施工阶段、尚无本图实体或出口记录时调用。
// 边界：岸边普通矿机按常规塔距缺矿时才从头换用短带，只有成功尝试的实体、出口与覆盖记录进入后续施工。
func placeMining(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog) (industryplan.PlanetActual, []MiningCoverage, error) {
	if actual, coverage, applied := tryMiningWitness(ctx, req, input, catalog); applied {
		return actual, coverage, nil
	}
	if err := ctx.Err(); err != nil {
		return industryplan.PlanetActual{}, nil, err
	}
	trial := *req
	var actual industryplan.PlanetActual
	var coverage []MiningCoverage
	err := appendMining(ctx, &trial, input, &actual, &coverage, catalog)
	issue, typed := err.(*Error)
	stableFailure := typed && issue.Code == "PLANET_MINING_SITE"
	if stableFailure && req.wet != nil && req.groundPad != nil && input.Plan.Mines[issue.mineIndex].FacilityID == 2301 {
		// 缩短首台矿机的接驳带也会改变后续塔位，不能接着失败尝试的实体编号继续摆放。
		input.Options.nearMineTowers = true
		trial, actual, coverage = *req, industryplan.PlanetActual{}, nil
		retry := appendMining(ctx, &trial, input, &actual, &coverage, catalog)
		next, typed := retry.(*Error)
		stableFailure = typed && next.Code == "PLANET_MINING_SITE" && next.mineIndex == issue.mineIndex
		if retry == nil {
			err = nil
		} else if ctx.Err() != nil {
			err = ctx.Err()
		} else if next, ok := retry.(*Error); ok && next.Code == "PLANET_MINING_SITE" {
			// 全部前项均已接通才会走到后一矿种。同一项则按实接速率决定可保留的本星矿量。
			if next.mineIndex > issue.mineIndex || next.mineIndex == issue.mineIndex && next.AvailableRatePerMinute > issue.AvailableRatePerMinute {
				err = next
			}
		}
	}
	if stableFailure && input.Options.multiBeltMining && input.Plan.Mines[issue.mineIndex].FacilityID == 2316 && issue.coveredMinePoints > 0 {
		actual, coverage, err := retryPackedMine(ctx, req, input, catalog, issue)
		if err == nil || ctx.Err() != nil {
			return actual, coverage, err
		}
		if mines := coalFirstMiningFallback(input.Plan.Mines, issue.mineIndex); mines != nil {
			// 只在原矿序确实缺煤时重排。其它矿顺序及合同不变；必须在新占地中全部接通。
			input.Plan.Mines = mines
			trial, actual, coverage = *req, industryplan.PlanetActual{}, nil
			if retry := appendMining(ctx, &trial, input, &actual, &coverage, catalog); retry == nil {
				*req = trial
				return actual, coverage, nil
			}
			if ctx.Err() != nil {
				return industryplan.PlanetActual{}, nil, ctx.Err()
			}
			// 备选的失败下标、矿序与原合同不一致，不能替换原退件或缓存对应容量。
		}
		return industryplan.PlanetActual{}, nil, err
	}
	if err != nil {
		if stableFailure && ctx.Err() == nil {
			failure := err.(*Error)
			failure.miningRange = exhaustedMiningRange(failure, input.Plan.Mines[failure.mineIndex])
		}
		return industryplan.PlanetActual{}, nil, err
	}
	*req = trial
	return actual, coverage, nil
}

// coalFirstMiningFallback 将碰到前置矿区占地的煤合同移到首位。其它物品的先后及设备规格不变。
func coalFirstMiningFallback(mines []industryplan.Mine, failed int) []industryplan.Mine {
	if failed <= 0 || failed >= len(mines) || mines[failed].ItemID != 1006 {
		return nil
	}
	result := slices.Clone(mines)
	copy(result[1:failed+1], result[:failed])
	result[0] = mines[failed]
	return result
}

// minePacking 表示同一矿种尝试的网格顺序。其它矿种仍沿用该星原有的采序与设备。
type minePacking struct {
	item         int
	fineFirst    bool
	reverseSeeds bool
}

// retryPackedMine 在完整采集合同缺矿时重摆。只交付一套同时接通所有矿种的实物；
// 各方案都在同项耗尽时，保留实接最高的一套及它的其它矿回执。
func retryPackedMine(ctx context.Context, req *Request, input ProductionRequest, catalog *placement.Catalog, initial *Error) (industryplan.PlanetActual, []MiningCoverage, error) {
	best := initial
	sameIndex := true
	attempts := []minePacking{{item: initial.Item, fineFirst: true}, {item: initial.Item}}
	if initial.Item == 1006 {
		// 煤堆的候选矿机可能互相争矿点或塔位。只在原两条后备仍缺煤时反向扫描种子，沿用相同位姿、带路及整星验收。
		attempts = append(attempts, minePacking{item: initial.Item, fineFirst: true, reverseSeeds: true})
	}
	for _, packing := range attempts {
		input.Options.minePacking = packing
		trial := *req
		var actual industryplan.PlanetActual
		var coverage []MiningCoverage
		err := appendMining(ctx, &trial, input, &actual, &coverage, catalog)
		if err == nil {
			*req = trial
			return actual, coverage, nil
		}
		if ctx.Err() != nil {
			return industryplan.PlanetActual{}, nil, ctx.Err()
		}
		next, ok := err.(*Error)
		if !ok || next.Code != "PLANET_MINING_SITE" {
			sameIndex = false
			continue
		}
		sameIndex = sameIndex && next.mineIndex == initial.mineIndex
		if next.mineIndex > best.mineIndex || next.mineIndex == best.mineIndex && next.AvailableRatePerMinute > best.AvailableRatePerMinute {
			best = next
		}
	}
	if sameIndex {
		best.miningRange = exhaustedMiningRange(best, input.Plan.Mines[best.mineIndex])
	}
	return industryplan.PlanetActual{}, nil, best
}

// miningVeinPoints 从同一份存档构造采集和碰撞依据，供合同选址与选中的矿堆扩采共用。
func miningVeinPoints(req *Request, input ProductionRequest) []veinPoint {
	points := make([]veinPoint, 0, len(input.Resources.Veins))
	for _, vein := range input.Resources.Veins {
		p, err := savePosition(vein.Position)
		if err != nil || vein.ID <= 0 || vein.Amount <= 0 || vein.IsSurfaceMiningBlocked() {
			continue
		}
		rate := 0.0
		if vein.Rate != nil {
			rate = *vein.Rate * 60
		}
		v := placement.Vector{vein.Position.X, vein.Position.Y, vein.Position.Z}
		lift, radius := veinCollider(vein.VeinType)
		normal := v.Scale(1 / math.Sqrt(v.Dot(v)))
		point := veinPoint{id: vein.ID, item: vein.ItemID, kind: vein.VeinType, p: p, v: v, colliderCenter: v.Add(normal.Scale(lift)), colliderRadius: radius, occupied: len(vein.MinerEntityIDs) != 0, rate: rate, amount: vein.Amount}
		if vein.VeinType != 7 && (req.Foundation == "construction" || req.Foundation == "planet") {
			// 原版铺地将露出的固矿移到改造地高下 0.13 米，再沿法向更新其碰撞球。
			point.pavedCenter = normal.Scale(200.2 - reformedVeinDepth + lift)
		}
		points = append(points, point)
	}
	return points
}

// appendMining 职责：放置真实矿机和接驳；使用：逐星可验证矿业流量；边界：仅按每矿点基础速率计数。
func appendMining(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual, mining *[]MiningCoverage, catalog *placement.Catalog) (failure error) {
	priorPorts := append([]industryplan.Port(nil), actual.Ports...)
	points := miningVeinPoints(req, input)
	infinite := map[int]bool{}
	for _, resource := range input.Resources.Planet.Resources {
		infinite[int(resource.ItemID)] = resource.Infinite
	}
	witness, _ := ctx.Value(miningWitnessReplayKey{}).(*miningWitnessReplay)
	var replay *miningReplay
	if witness == nil {
		replay = beginMiningReplay(ctx, req, input, points)
	}
	defer replay.finish()
	var neighborhoods veinNeighborhoods
	var surface *minerSurface
	batch, _ := ctx.Value(sourceSurveyBatchKey{}).(bool)
	var shortfalls []*Error
	if batch {
		defer func() {
			if len(shortfalls) == 0 || ctx.Err() != nil {
				return
			}
			first := shortfalls[0]
			for _, issue := range shortfalls[1:] {
				first.surveyShortfalls = append(first.surveyShortfalls, industryplan.SourcePlacementLimit{ItemID: issue.Item, AvailableRatePerMinute: issue.AvailableRatePerMinute})
			}
			failure = first
		}()
	}
nextMine:
	for mineIndex, mine := range input.Plan.Mines {
		if mine.FacilityID != 2301 && mine.FacilityID != 2316 && mine.FacilityID != 2307 && mine.FacilityID != 2306 {
			return &Error{PlanetID: req.PlanetID, Item: mine.ItemID, Code: "PLANET_MINING_DEVICE", Message: "此采集设备缺少可靠的原版落点与接驳规则"}
		}
		if mine.SpeedMultiplier == 0 {
			mine.SpeedMultiplier = 1
		}
		if mine.FacilityMultiplier == 0 {
			mine.FacilityMultiplier = 1
		}
		large := mine.FacilityID == 2316
		factor := mine.FacilityMultiplier
		if large && (factor < 1 || factor > 3 || math.Abs(factor*10-math.Round(factor*10)) > 1e-6) || !large && factor != 1 {
			return &Error{PlanetID: req.PlanetID, Item: mine.ItemID, Code: "PLANET_MINING_SPEED", Message: "设备倍率超出所选原版矿机的可达档位"}
		}
		remaining, covered := mine.RatePerMinute, 0
		var sharedPoints int
		owners := uint8(1)
		var shore liquidSiteCursor
		var search minerSearch
		firstMiner := len(*mining)
		connectedStorage := 0
		exporting := false
		for _, port := range input.Plan.Ports {
			if port.ItemID == mine.ItemID && port.Kind == "export" {
				exporting = true
			}
		}
		for remaining > 1e-6 {
			if err := ctx.Err(); err != nil {
				return err
			}
			choice := miningChoice{mineIndex: mineIndex, item: mine.ItemID, facility: mine.FacilityID, speed: mine.SpeedMultiplier, setting: factor, remaining: remaining, exporting: exporting}
			if input.Options.MaximizeMiningOutput && (mine.FacilityID == 2301 || large) {
				choice.remaining = math.Inf(1) // 即使一台已能完成小订单，也继续比较可接出的速率，满带即可定点。
			}
			// 油井选实际速率最高的可接驳井，泵选第一段可接驳岸线。两者的单台选址都与剩余需求无关。
			if mine.FacilityID == 2306 || mine.FacilityID == 2307 {
				choice.remaining = 0
			}
			var layout []Object
			var ids []int
			var rate float64
			var reused bool
			if witness != nil && (mine.FacilityID == 2301 || large) {
				if neighborhoods == nil {
					neighborhoods = witnessMiningNeighborhoods(points, input.Plan.Mines, catalog)
				}
				if surface == nil {
					surface = newMinerSurface(*req, catalog)
				}
				var err error
				layout, ids, rate, err = witness.take(ctx, req, input, mine, points, neighborhoods, surface, catalog, exporting)
				if err != nil {
					return err
				}
				reused = true
			} else {
				layout, ids, rate, reused = replay.restore(choice, &owners, &shore)
			}
			if !reused {
				var err error
				switch mine.FacilityID {
				case 2307:
					if surface == nil {
						surface = newMinerSurface(*req, catalog)
					}
					layout, ids, rate, err = findOilOnSurface(ctx, *req, input.Options, mine, points, catalog, exporting, surface)
				case 2306:
					if surface == nil {
						surface = newMinerSurface(*req, catalog)
					}
					layout, rate, err = findLiquidOnSurface(ctx, *req, input, mine, catalog, exporting, &shore, surface)
				default:
					if neighborhoods == nil {
						reach := float64(minerScanRadius)
						if slices.ContainsFunc(input.Plan.Mines, func(m industryplan.Mine) bool { return m.FacilityID == 2316 }) {
							// 大矿机的高架机翼伸出根节点十余米；按实际建造盒和最大矿石球扩展候选。
							reach = max(reach, recordRadius(catalog, blueprint.Building{ItemID: 2316, ModelIndex: 256})+2)
						}
						neighborhoods = indexVeinNeighborhoods(points, reach)
					}
					if surface == nil {
						surface = newMinerSurface(*req, catalog)
					}
					fineFirst := large && input.Options.minePacking.item == mine.ItemID && input.Options.minePacking.fineFirst
					layout, ids, rate, err = findMiner(ctx, *req, input.Options, mine, points, neighborhoods, catalog, exporting, choice.remaining, 0, owners, &search, fineFirst, surface)
					// 只有独占落点已耗尽且合同仍缺货，才复核本图新普通矿机用过的矿点。已占空地只会增加。
					if err == nil && len(layout) == 0 && mine.FacilityID == 2301 && owners == 1 && slices.ContainsFunc(points, func(p veinPoint) bool {
						return p.item == int64(mine.ItemID) && p.newMiners > 0 && p.newMiners < industryplan.MaxOrdinaryMinersPerVein
					}) {
						owners = industryplan.MaxOrdinaryMinersPerVein
						layout, ids, rate, err = findMiner(ctx, *req, input.Options, mine, points, neighborhoods, catalog, exporting, choice.remaining, 0, owners, &search, false, surface)
					}
					if err == nil && len(layout) == 0 {
						layout, ids, rate, err = findMiner(ctx, *req, input.Options, mine, points, neighborhoods, catalog, exporting, choice.remaining, 0, owners, &search, !fineFirst, surface)
					}
				}
				if err != nil {
					return err
				}
			}
			if !reused && (len(layout) > 0 || (mine.FacilityID == 2301 || mine.FacilityID == 2306 || large) && ctx.Err() == nil) {
				// 固矿细网格或水泵余下岸线已扫尽时，只记同一施工前缀后的确定失败。
				replay.remember(choice, layout, ids, rate, owners, shore)
			}
			if len(layout) == 0 || rate <= 0 {
				issue := &Error{PlanetID: req.PlanetID, Item: mine.ItemID, Code: "PLANET_MINING_SITE",
					mineIndex: mineIndex, coveredMinePoints: covered, AvailableRatePerMinute: mine.RatePerMinute - remaining,
					Message: exhaustedMineMessage(covered, remaining)}
				if !batch {
					return issue
				}
				shortfalls = append(shortfalls, issue)
				// 只保留第一处失败之前的严格回放前缀。后段继续试排的占用用于本次联合修复。
				replay = nil
				continue nextMine
			}
			report, fresh, shared := recordMineCoverage(len(req.Objects), mine, layout[0].First, points, ids, rate, infinite[mine.ItemID])
			covered += fresh
			sharedPoints += shared
			*mining = append(*mining, report)
			req.Objects = append(req.Objects, layout...)
			if surface != nil {
				surface.add(layout, catalog)
			}
			// 采集接驳的第二条记录为带路直连的同物品库存塔。
			connectedStorage += int(layout[1].Building.Parameters[3])
			remaining -= rate
		}
		if sharedPoints > 0 {
			name := fmt.Sprint(mine.ItemID)
			if fs, err := facts.Load(); err == nil {
				if f, ok := fs.Lookup(mine.ItemID); ok {
					name = f.Name
				}
			}
			actual.Warnings = append(actual.Warnings, fmt.Sprintf("%s有 %d 个矿点由本图多台普通矿机共同开采。剩余矿量按唯一矿点统计，共用矿点可能较早枯竭，届时请复核采速。", name, sharedPoints))
		}
		actual.Ports = append(actual.Ports, industryplan.Port{ItemID: mine.ItemID, Kind: "mining", RatePerMinute: mine.RatePerMinute})
		if mine.FacilityID == 2306 {
			actual.Warnings = append(actual.Warnings, "抽水站落位已经核对原版的四个陆地点和四个进液点")
		}
		remaining = mine.RatePerMinute
		exportRate := 0.0
		for _, port := range input.Plan.Ports {
			if port.ItemID != mine.ItemID || port.Kind != "export" && port.Kind != "external-export" {
				continue
			}
			covered := 0.0
			for _, existing := range actual.Ports {
				if existing.ItemID == port.ItemID && existing.Kind == port.Kind && existing.PeerPlanetID == port.PeerPlanetID {
					covered += existing.RatePerMinute
				}
			}
			use := min(port.RatePerMinute-covered, remaining)
			if use > 1e-6 {
				remaining -= use
				if port.Kind == "export" {
					exportRate += use
				}
				port.RatePerMinute = covered + use
				// 出矿带只证明出口流量，已有库存回执由 addActualPort 保留。
				port.StorageItems = 0
				addActualPort(actual, port)
			}
		}
		// 只把矿源实际承担的出口分摊给直连库存塔，单塔直接发货量不能超过其矿机和带路的实测容量。
		for _, placed := range (*mining)[firstMiner:] {
			if exportRate <= 0 {
				break
			}
			use := min(exportRate, placed.RatePerMinute)
			req.addFleetFeed(req.Objects[placed.BuildingIndex+1].Building.Index, mine.ItemID, use)
			exportRate -= use
		}
		// 制造可由进口共同供料；只把守恒后的矿源余量分配到真实直连塔库存。
		remaining = min(remaining, miningStockSurplus(input.Plan, *actual, priorPorts, mine.ItemID))
		for _, port := range input.Plan.Ports {
			if port.ItemID != mine.ItemID || port.Kind != "delivery" && port.Kind != "storage" {
				continue
			}
			covered, stored := 0.0, 0
			for _, old := range actual.Ports {
				if old.ItemID == port.ItemID && old.Kind == port.Kind && old.PeerPlanetID == port.PeerPlanetID {
					covered, stored = old.RatePerMinute, old.StorageItems
				}
			}
			use := min(max(0, port.RatePerMinute-covered), remaining)
			if use > 1e-6 {
				capacity := min(connectedStorage, max(0, port.StorageItems-stored))
				remaining -= use
				connectedStorage -= capacity
				port.RatePerMinute, port.StorageItems = covered+use, stored+capacity
				addActualPort(actual, port)
			}
		}
	}
	return nil
}

// exhaustedMineMessage 格式化缺矿施工回执，复用时使用当前需求减去同一施工可接的速率。
func exhaustedMineMessage(covered int, remaining float64) string {
	return fmt.Sprintf("可避让并接驳的采集点不足，已接驳 %d 个矿点，尚缺 %.3f 件/分钟", covered, remaining)
}

// recordMineCoverage 登记落位后的实际覆盖，返回首采点数和首次共采点数。每个有限矿点只向整星储量贡献一次。
func recordMineCoverage(index int, mine industryplan.Mine, pos Position, points []veinPoint, ids []int, rate float64, infinite bool) (MiningCoverage, int, int) {
	row := MiningCoverage{BuildingIndex: index, ItemID: mine.ItemID, FacilityID: mine.FacilityID, Position: pos, RatePerMinute: rate}
	var total int64
	fresh, shared := 0, 0
	for _, i := range ids {
		v := &points[i]
		if v.newMiners == 0 {
			row.NewCoveredItems += v.amount
			fresh++
		} else if v.newMiners == 1 {
			shared++
		}
		if mine.FacilityID == 2301 {
			v.newMiners++
		} else {
			v.occupied = true
		}
		row.VeinIDs = append(row.VeinIDs, v.id)
		total += v.amount
	}
	if (mine.FacilityID == 2301 || mine.FacilityID == 2316) && !infinite {
		row.CoveredItems = &total
	}
	return row, fresh, shared
}

// miningStockSurplus 职责：核对真实矿源在制造、供电和外送后的可储存余量；使用：直连矿区塔库存分配；边界：进口仍须由整星终检证明，不把额定制造容量当作实际工艺消耗。
func miningStockSurplus(plan industryplan.PlanetPlan, actual industryplan.PlanetActual, priorPorts []industryplan.Port, item int) float64 {
	remaining, fuel, priorExportSupply := 0.0, 0.0, 0.0
	// 前序模块已完成的出口不占用新矿；先扣除已知来源，避免同一进口或制造产出重复计入。
	for _, port := range priorPorts {
		if port.ItemID != item {
			continue
		}
		switch port.Kind {
		case "mining":
			priorExportSupply -= port.RatePerMinute
		case "export", "external-export":
			for _, desired := range plan.Ports {
				if desired.ItemID == item && desired.Kind == port.Kind && desired.PeerPlanetID == port.PeerPlanetID {
					priorExportSupply += min(port.RatePerMinute, desired.RatePerMinute)
					break
				}
			}
		}
	}
	for _, port := range actual.Ports {
		if port.ItemID != item {
			continue
		}
		switch port.Kind {
		case "mining":
			remaining += port.RatePerMinute
		case "delivery", "storage":
			remaining -= port.RatePerMinute
		}
	}
	for _, port := range plan.Ports {
		if port.ItemID != item {
			continue
		}
		switch port.Kind {
		case "import", "external":
			remaining += port.RatePerMinute
			priorExportSupply -= port.RatePerMinute
		case "export", "external-export":
			remaining -= port.RatePerMinute
		case "power-fuel":
			fuel += port.RatePerMinute
		}
	}
	for _, production := range plan.Plan.Productions {
		for _, input := range production.Inputs {
			if input.ItemID == item {
				remaining -= input.RatePerMinute
			}
		}
		for _, output := range production.Outputs {
			if output.ItemID == item {
				remaining += output.RatePerMinute
				priorExportSupply -= output.RatePerMinute
			}
		}
	}
	if power := plan.Power; power != nil {
		ratedFuel := 0.0
		for _, source := range power.Sources {
			if source.FuelItemID == item {
				ratedFuel += source.FuelRatePerMinute
			}
		}
		if len(power.Sources) == 0 && power.FuelItemID == item {
			ratedFuel = power.FuelRatePerMinute
		}
		fuel = max(fuel, ratedFuel)
	}
	return max(0, remaining-fuel+max(0, priorExportSupply))
}

// minerSite 使用半格整数坐标和朝向区分同一矿区的候选，不把本机后面新增的采矿占用计入静态覆盖。
type minerSite struct{ latitude, longitude, yaw int }

// minerCandidate 保存当前矿区快照的真实覆盖。选址时仍按现有矿机数、占地和带路判断。
type minerCandidate struct {
	point    geometry.WorldPoint
	ids      []int
	blocked  bool
	lastPass uint64 // 同一半格位姿可由相邻矿点多次枚举，本轮首次检查后才登记。
}

// minerSurface 保存同一轮落点的实体、矿物索引及下一建筑编号。每接好一条新矿带，扩采只追加新占用。
type minerSurface struct {
	occupied, minerals obstacleIndex
	nextIndex          int32
}

// newMinerSurface 构建一次矿区的现有障碍和建筑编号。边界：同一次追加矿机只增占用。
func newMinerSurface(req Request, catalog *placement.Catalog) *minerSurface {
	return &minerSurface{newObstacleIndex(extendOccupancy(req, catalog)), newObstacleIndex(req.minerals), nextObjectIndex(req.Objects)}
}

// add 把新建的实际接驳加入索引。使用：布局成功后；边界：不改变存档障碍和矿物。
func (surface *minerSurface) add(layout []Object, catalog *placement.Catalog) {
	for _, obstacle := range extendOccupancy(Request{Objects: layout}, catalog) {
		surface.occupied.add(obstacle)
	}
	surface.nextIndex = max(surface.nextIndex, nextObjectIndex(layout))
}

// findMiner 职责：枚举实际矿点附近的原版矿机位姿；使用：当前物品还缺矿，扩采细扫可传入已接通的速率下限。
// 边界：拒绝混矿、占矿与无有效出带的接驳，最优候选不能严格超过下限时返回空结果。
func findMiner(ctx context.Context, req Request, options ProductionOptions, mine industryplan.Mine, points []veinPoint, neighborhoods veinNeighborhoods, catalog *placement.Catalog, exporting bool, remaining, beatRate float64, owners uint8, search *minerSearch, fine bool, surface *minerSurface) ([]Object, []int, float64, error) {
	occupied, minerals := surface.occupied, surface.minerals
	large := mine.FacilityID == 2316
	model := int16(57)
	if large {
		model = 256
	}
	indices := surface.nextIndex
	base := blueprint.Building{Index: indices, ItemID: int16(mine.FacilityID), ModelIndex: model, InputObjIdx: -1, OutputObjIdx: -1}
	if large {
		base.Parameters = make([]int32, 2048)
		// 矿机库存设为本地仓储。全部出矿经核验过的带路进入接驳塔，由塔按合同配送。
		base.Parameters[0], base.Parameters[3] = int32(mine.ItemID), 10000
		base.Parameters[192+4], base.Parameters[193+4] = 1, 1
		// BuildingParameters.ApplyPrebuildParametersToEntity 的原版索引为 320+9，10000 表示 100%。
		base.Parameters[329] = int32(math.Round(mine.FacilityMultiplier * 10000))
	}
	minerRadius := groundRadius(catalog, base)
	bodyReach := recordRadius(catalog, base) + 1.5
	shapes, err := catalog.Shapes(base.ItemID, base.ModelIndex)
	if err != nil {
		return nil, nil, 0, err
	}
	var best []Object
	var bestIDs []int
	bestRate := 0.0
	pack := large && options.multiBeltMining && options.minePacking.item == mine.ItemID
	search.reverseSeeds = pack && options.minePacking.reverseSeeds
	pointRate := industryplan.SolidMiningRate(mine.FacilityID, mine.SpeedMultiplier, mine.FacilityMultiplier)
	maxLanes := miningOutletCount(options, mine.FacilityID)
	outletLimit := math.Inf(1)
	guard := 0.0
	if options.retrySmallMineProjection {
		guard = smallMinerProjectionGuard
	}
	measure := func(p Position, yaw float64) *minerCandidate {
		pt, err := world(p)
		if err != nil {
			return nil
		}
		// 无法采出目标矿石的位姿不需要扫描整套机身与支脚建造盒。
		ids := minerCoverageAt(p, pt, yaw, large, mine.ItemID, points, neighborhoods, 255, guard)
		if len(ids) == 0 || minerOverlapsVein(p, pt, yaw, shapes, points, neighborhoods, bodyReach) {
			return nil
		}
		return &minerCandidate{point: pt, ids: ids}
	}
	search.pass++
	for pose := range search.candidates(ctx, mine.ItemID, points, owners, fine, options.reverseMineHeading, measure) {
		site := pose.site
		// 同次查找里矿权、障碍和带路固定，最佳速率只升，同速只取占点更少的位姿。
		// 首次未入选的同位姿无需再次布带。新增矿机、共采或细扫均会换轮重新比较。
		if site.lastPass == search.pass {
			continue
		}
		site.lastPass = search.pass
		ids := site.ids
		rate := float64(len(ids)) * pointRate
		// 首条带接通后，同规格矿机即使每个允许的出口都接通，也只能达到该总带速。
		possible := min(rate, outletLimit)
		if possible <= beatRate || possible < bestRate || possible == bestRate && (!pack || len(ids) >= len(bestIDs)) || slices.ContainsFunc(ids, func(i int) bool { return points[i].occupied || points[i].newMiners >= owners }) {
			continue
		}
		if occupied.conflicts(site.point, minerRadius) || large && occupied.stationConflict(site.point, base.ItemID) {
			site.blocked = true
			continue
		}
		miner := Object{Building: base, First: pose.position, Second: pose.position, Item: mine.ItemID, Module: "矿区"}
		miner.Building.Yaw, miner.Building.Yaw2 = float32(pose.yaw), float32(pose.yaw)
		layout, capacity := req.minerTransport(miner, options, occupied, minerals, catalog, exporting, pose.yaw, pose.step)
		if len(layout) == 0 {
			site.blocked = true
			continue
		}
		outletLimit = float64(maxLanes) * capacity
		lanes := 1
		if maxLanes > 1 && rate > capacity {
			layout, lanes = req.addMinerSideBelts(layout, occupied, minerals, catalog, rate, capacity)
		}
		rate = min(rate, float64(lanes)*capacity)
		if rate <= beatRate {
			continue
		}
		// 部分侧口受阻仍可用该候选。达到整机出带上限或本单需求时，保留最先接通的位置。
		// 带已满而扫描范围仍多占矿点时，后备搜索继续找同等带速、正好够用的位姿，余下矿点可供下一台使用。
		if rate+1e-6 >= remaining || rate == float64(maxLanes)*capacity && (!pack || pointRate*float64(len(ids)-1) < rate) {
			return layout, ids, rate, nil
		}
		if rate > bestRate || pack && rate == bestRate && len(ids) < len(bestIDs) {
			best, bestIDs, bestRate = layout, ids, rate
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, 0, err
	}
	return best, bestIDs, bestRate, nil
}

// minerOverlapsVein 核对原版矿机的机身及支脚与矿物碰撞球；开采扇区内的矿石仍可落在盒外。
func minerOverlapsVein(p Position, pt geometry.WorldPoint, yaw float64, shapes []placement.Collider, points []veinPoint, neighborhoods veinNeighborhoods, reach float64) bool {
	center := placement.Vector{float64(pt.X), float64(pt.Y), float64(pt.Z)}
	up := center.Scale(1 / math.Sqrt(center.Dot(center)))
	east := placement.Vector{math.Cos(p.Longitude), 0, math.Sin(p.Longitude)}
	north := east.Cross(up)
	s, c := math.Sincos(yaw * math.Pi / 180)
	right, forward := east.Scale(c).Sub(north.Scale(s)), east.Scale(s).Add(north.Scale(c))
	cell := obstacleCellKey(obstacleCell(center[0]), obstacleCell(center[1]), obstacleCell(center[2]))
	for _, index := range neighborhoods[cell] {
		point := &points[index]
		// 原版角色实测支脚相切距离 0.487～0.500 米，保留粘贴投影误差。
		radius := point.colliderRadius + .04
		if minerHitsSphere(point.colliderCenter.Sub(center), right, up, forward, shapes, reach, radius) ||
			point.pavedCenter != (placement.Vector{}) && minerHitsSphere(point.pavedCenter.Sub(center), right, up, forward, shapes, reach, radius) {
			return true
		}
	}
	return false
}

// minerHitsSphere 核对一种真实地高下的矿石球与原版矿机的局部轴对齐建造盒。
func minerHitsSphere(delta, right, up, forward placement.Vector, shapes []placement.Collider, reach, radius float64) bool {
	if delta.Dot(delta) > reach*reach {
		return false
	}
	x, y, z := delta.Dot(right), delta.Dot(up), delta.Dot(forward)
	for i := range shapes {
		box := &shapes[i]
		// 大矿机的机翼高于大多数矿石，先用盒子高度排除相离的球，再按原轴序计算到盒子的距离。
		dy := math.Abs(y-float64(box.Position[1])) - float64(box.Extents[1])
		if dy > radius {
			continue
		}
		dx := math.Abs(x-float64(box.Position[0])) - float64(box.Extents[0])
		dz := math.Abs(z-float64(box.Position[2])) - float64(box.Extents[2])
		dx, dy, dz = max(0, dx), max(0, dy), max(0, dz)
		if dx*dx+dy*dy+dz*dz <= radius*radius {
			return true
		}
	}
	return false
}

// minerCoverage 职责：复现原版 paste 的采矿区域形状；使用：原始选址及凭证；边界：不额外收紧原版扇区。
func minerCoverage(p Position, pt geometry.WorldPoint, yaw float64, large bool, item int, points []veinPoint, neighborhoods veinNeighborhoods, owners uint8) []int {
	return minerCoverageAt(p, pt, yaw, large, item, points, neighborhoods, owners, 0)
}

// minerCoverageAt 职责：扫描采区矿点；使用：守边复核和已确认终版变化后的本星重试；边界：guard 为零时沿用原版边线。
func minerCoverageAt(p Position, pt geometry.WorldPoint, yaw float64, large bool, item int, points []veinPoint, neighborhoods veinNeighborhoods, owners uint8, guard float64) []int {
	center := placement.Vector{float64(pt.X), float64(pt.Y), float64(pt.Z)}
	up := placement.Vector{math.Cos(p.Latitude) * math.Sin(p.Longitude), math.Sin(p.Latitude), -math.Cos(p.Latitude) * math.Cos(p.Longitude)}
	east := placement.Vector{math.Cos(p.Longitude), 0, math.Sin(p.Longitude)}
	north := east.Cross(up)
	s, c := math.Sincos(yaw * math.Pi / 180)
	forward := east.Scale(s).Add(north.Scale(c))
	right := forward.Cross(up)
	distance := 1.2
	maxDistance2 := float64(minerScanRadius * minerScanRadius)
	if large {
		distance = 10
		maxDistance2 = 100
	}
	for i := range center {
		center[i] -= forward[i] * distance
	}
	var ids []int
	cell := obstacleCellKey(obstacleCell(center[0]), obstacleCell(center[1]), obstacleCell(center[2]))
	for _, i := range neighborhoods[cell] {
		v := &points[i]
		if v.kind == 7 {
			continue
		}
		d := placement.Vector{v.v[0] - center[0], v.v[1] - center[1], v.v[2] - center[2]}
		squaredDistance := d.Dot(d)
		if squaredDistance > maxDistance2 {
			continue
		}
		var inside bool
		back := -d.Dot(forward)
		if large {
			inside = math.Abs(back) <= 7.75 && math.Abs(d.Dot(right)) <= 6.25
		} else {
			height := math.Abs(d.Dot(up))
			ground := math.Sqrt(max(0, squaredDistance-height*height))
			const cone = .73
			if guard > 0 {
				// 扇边的判据是 back - cone*ground，前后投影和水平距离均会随位置变化。
				coneGuard := (1 + cone) * guard
				edge := back - cone*ground
				if ground > 7.75+guard || height > 2+guard || edge < -coneGuard {
					continue
				}
				if ground <= guard || ground >= 7.75-guard || height >= 2-guard || edge <= coneGuard {
					return nil
				}
			}
			inside = ground > 0 && ground <= 7.75 && back/ground >= cone && height <= 2
		}
		if !inside {
			continue
		}
		if v.occupied || v.newMiners >= owners || v.item != int64(item) {
			return nil
		}
		ids = append(ids, i)
	}
	return ids
}

// minerTowerLengths 返回现版各类型采矿设备可试的全部直带塔距。
func minerTowerLengths(near bool, item int16) []int {
	// 密集矿区的近端塔位可能已被同区另一座塔占用，沿同一条出矿带继续核对远端塔位。
	lengths := []int{8, 10, 12, 15, 20, 25, 32, 40, 48, 56, 64, 80, 96}
	if !near || item != 2301 {
		// 油井与大矿机的机身可能碰到八格外的塔，沿用各自已验证的接驳距离。
		lengths = lengths[3:]
	}
	return lengths
}

// minerTransport 选择当前占用下首条可用中心带及所属接驳塔。
func (req *Request) minerTransport(miner Object, options ProductionOptions, occupied, minerals obstacleIndex, catalog *placement.Catalog, exporting bool, yaw, step float64) ([]Object, float64) {
	return req.minerTransportAtDistances(miner, options, occupied, minerals, catalog, exporting, yaw, step, minerTowerLengths(options.nearMineTowers, miner.Building.ItemID))
}

// minerTransportAtDistances 共用实际塔位与直带规则；上界可分别检查同一候选的每个允许距离。
func (req *Request) minerTransportAtDistances(miner Object, options ProductionOptions, occupied, minerals obstacleIndex, catalog *placement.Catalog, exporting bool, yaw, step float64, lengths []int) ([]Object, float64) {
	level := options.Setting.BeltLv
	if level == 0 {
		level = 3
	}
	capacity, err := transport.BeltCapacityPerMinute(level)
	if err != nil {
		return nil, 0
	}
	prefab, err := catalog.Geometry(miner.Building.ItemID, miner.Building.ModelIndex)
	if err != nil || len(prefab.PortPoses) == 0 || req.terrainConflict([]Object{miner}, catalog) {
		return nil, 0
	}
	port := 0
	if miner.Building.ItemID == 2316 {
		port = 1
	}
	portDistance := float64(prefab.PortPoses[port].Position[2])
	towerBuilding := blueprint.Building{ItemID: 2104, ModelIndex: 50}
	towerRadius := groundRadius(catalog, towerBuilding)
	beltRadius := recordRadius(catalog, blueprint.Building{ItemID: int16(2000 + level), ModelIndex: int16(34 + level)})
	latStep, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	east, north := math.Round(math.Sin(yaw*math.Pi/180)), math.Round(math.Cos(yaw*math.Pi/180))
	offset := func(value float64) Position {
		p := miner.First
		p.Longitude += east * step * value
		p.Latitude += north * float64(latStep) * value
		p.Height = 0
		return p
	}
	gridSize := 200 * (math.Abs(east)*math.Cos(miner.First.Latitude)*step + math.Abs(north)*float64(latStep))
	sourceOffset := max(1, int(math.Round(portDistance/gridSize)))
	sourcePoint := portDistance/gridSize - .025
	if miner.Building.ItemID == 2301 && sourceOffset > 1 && sourcePoint < float64(sourceOffset) {
		// 极区经格有时变宽，矿口出口仍保留在原端口。若首段超原版跨度，补上原来被跳过的整数格。
		first, firstErr := world(offset(sourcePoint))
		second, secondErr := world(offset(float64(sourceOffset + 1)))
		if firstErr == nil && secondErr == nil {
			if distance, err := geometry.DistanceSquared32(first, second); err == nil && distance > geometry.BeltLinkDistanceSquared {
				sourceOffset--
			}
		}
	}
	// 同一批次的矿机尚未进入占用索引。大矿机核对专用塔距，小矿机与近端塔核对实际静态建造盒。
	var minerCenter geometry.WorldPoint
	if miner.Building.ItemID == 2301 || miner.Building.ItemID == 2316 {
		minerCenter, err = world(miner.First)
		if err != nil {
			return nil, 0
		}
	}
	stationSlot := 4
	if east < 0 {
		stationSlot = 10
	} else if north > 0 {
		stationSlot = 7
	} else if north < 0 {
		stationSlot = 1
	}
	// 远塔沿用同一条直线的已核验前缀。塔位、偏移的末端带点及整条路线的跨区仍逐档检查。
	route := []Object{miner, {}}
	for _, length := range lengths {
		if sourceOffset >= length-2 {
			continue
		}
		towerPoint := offset(float64(length))
		if !validPosition(towerPoint) {
			continue
		}
		pw, err := world(towerPoint)
		if err != nil || occupied.conflicts(pw, towerRadius) || occupied.stationConflict(pw, towerBuilding.ItemID) || minerals.conflicts(pw, towerRadius) {
			continue
		}
		if miner.Building.ItemID == 2316 {
			dx, dy, dz := float32(pw.X-minerCenter.X), float32(pw.Y-minerCenter.Y), float32(pw.Z-minerCenter.Z)
			if dx*dx+dy*dy+dz*dz < placement.StationSpacingSquared(2104, 2316, true) {
				continue
			}
		} else if miner.Building.ItemID == 2301 && buildcore.PlanetStaticOverlap(catalog, miner.Building, towerBuilding, minerCenter, pw) {
			continue
		}
		towerIndex := miner.Building.Index + 1
		tower := Object{Building: towerBuilding, First: towerPoint, Second: towerPoint}
		if req.terrainConflict([]Object{tower}, catalog) {
			continue
		}
		route[1] = tower
		valid := true
		for col := sourceOffset + len(route) - 2; col <= length-2; col++ {
			last := col == length-2
			point := offset(float64(col))
			if col == sourceOffset {
				point = offset(sourcePoint)
			} else if last {
				point = offset(float64(col) + .1464)
			}
			index := miner.Building.Index + int32(len(route))
			// 原版带体槽 0 是出口；下一段的背面输入保持在槽 1，末段另用塔的实际端口。
			belt := blueprint.Building{Index: index, ItemID: int16(2000 + level), ModelIndex: int16(34 + level), Yaw: float32(yaw),
				InputObjIdx: -1, OutputObjIdx: index + 1, InputToSlot: 1, OutputFromSlot: 0, OutputToSlot: 1}
			if col == sourceOffset {
				belt.InputObjIdx = miner.Building.Index
				belt.InputFromSlot = int8(port)
			}
			if last {
				belt.OutputObjIdx, belt.OutputToSlot = towerIndex, int8(stationSlot)
				belt.Parameters = []int32{int32(miner.Item), 0}
			}
			obj := Object{Building: belt, First: point, Second: point, Item: miner.Item, Module: "矿区接驳"}
			w, err := world(point)
			if err != nil || occupied.conflicts(w, beltRadius) || minerals.conflicts(w, .45) || req.terrainConflict([]Object{obj}, catalog) {
				if !last {
					// 后续塔距更远，必经同一不可用的固定带点。
					return nil, 0
				}
				valid = false
				break
			}
			route = append(route, obj)
		}
		if !valid {
			continue
		}
		if occupied.surfaceRouteConflict(route, catalog) < 0 {
			remote := 0
			if exporting {
				remote = 1
			}
			route[1] = stationObject(towerIndex, towerPoint, miner.Item, 1, remote, options.Setting.RequestStationWarpers)
			route[1].Building.Parameters[192+stationSlot*4] = 2
			return route, capacity
		}
		route = route[:len(route)-1]
	}
	return nil, 0
}

// addActualPort 职责：合并受同一边界身份约束的实际流量；使用：矿区和制造共同输出；边界：不同对端从不合并。
func addActualPort(actual *industryplan.PlanetActual, next industryplan.Port) {
	for i := range actual.Ports {
		p := &actual.Ports[i]
		if p.Kind == next.Kind && p.ItemID == next.ItemID && p.PeerPlanetID == next.PeerPlanetID {
			p.RatePerMinute = next.RatePerMinute
			p.StorageItems = max(p.StorageItems, next.StorageItems)
			return
		}
	}
	actual.Ports = append(actual.Ports, next)
}

// smallMineProjection 职责：保留原始存档矿点及空间索引；使用：整星 Area 冻结后核对临界小矿机；边界：不包含本轮选址中不断变化的矿权。
type smallMineProjection struct {
	points        []veinPoint
	neighborhoods veinNeighborhoods
}

// verifySmallMinerProjection 职责：用最终 Area 和真实粘贴锚点证明临界矿机的覆盖；使用：整星编码前；边界：点集变化时不提供产能回执。
func verifySmallMinerProjection(ctx context.Context, request Request, doc blueprint.Document, anchor Position) error {
	proof := request.smallMineProjection
	if proof == nil {
		return nil
	}
	fail := func(row MiningCoverage, message string) error {
		return &Error{PlanetID: request.PlanetID, Item: row.ItemID, Module: "矿区", Code: "PLANET_MINING_PROJECTION",
			Message: fmt.Sprintf("小矿机 %d %s", row.BuildingIndex, message)}
	}
	var critical []MiningCoverage
	var records []blueprint.Building
	for _, row := range request.mineCoverage {
		if row.FacilityID != 2301 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if row.BuildingIndex < 0 || row.BuildingIndex >= len(doc.Buildings) || doc.Buildings[row.BuildingIndex].ItemID != 2301 {
			return fail(row, "在终版缺少对应矿机记录")
		}
		record := doc.Buildings[row.BuildingIndex]
		pt, err := world(row.Position)
		if err != nil {
			return err
		}
		yaw := float64(record.Yaw)
		// 余量仅分流需要精确投影的矿机。未命中任何边界的候选不受保守阈值约束。
		if len(minerCoverageAt(row.Position, pt, yaw, false, row.ItemID, proof.points, proof.neighborhoods, 255, smallMinerProjectionGuard)) != 0 {
			continue
		}
		critical = append(critical, row)
		records = append(records, record)
	}
	if len(records) == 0 {
		return nil
	}
	// 分图只重编对象索引，最终公开锚点的经度归一与此处相同。只投影临界原始记录。
	anchor.Longitude = math.Remainder(anchor.Longitude, 2*math.Pi)
	doc.Buildings, doc.Reform = records, nil
	pasted, err := ProjectDocument(ctx, doc, anchor, "")
	if err != nil {
		return err
	}
	for i, object := range pasted {
		row := critical[i]
		pt, err := world(object.First)
		if err != nil {
			return err
		}
		ids := minerCoverage(object.First, pt, float64(object.Building.Yaw), false, row.ItemID, proof.points, proof.neighborhoods, 255)
		if !slices.EqualFunc(ids, row.VeinIDs, func(idx int, id int64) bool { return proof.points[idx].id == id }) {
			return fail(row, "按最终蓝图坐标粘贴后覆盖改变，本星需以有余量的位置重新选址")
		}
	}
	return nil
}
