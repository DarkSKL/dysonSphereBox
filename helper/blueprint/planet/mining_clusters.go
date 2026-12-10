package planet

// 文件职责：在已参与订单的固矿矿堆内追加实际可接驳的矿机。
// 使用：由勾选扩采的整星施工调用。边界：矿区新增额定能力单独列示，订单端口保持原需求。

import (
	"context"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/transport"
)

// clusterMining 记录本次整星试排允许新增和确实接出的矿机数，供下游电力或物流受限时回退。
type clusterMining struct {
	limit, placed int
	reverse       bool
	trimPower     bool
	// incumbent 只用于反向候选。全量矿机出带仍不优于已验方案时，后续的供电与编码不能提高这个上界。
	incumbent []MiningCoverage
}

// reverseDominated 可在没有旧工区后备被本轮启用时淘汰不可能胜出的反向矿路。
// 有后备时仍跑原校验：末段失败可能触发换工区，继而改变尚可接驳的矿位。
func (exp *clusterMining) reverseDominated(mining []MiningCoverage, trial *moduleSubdivision) bool {
	return exp.incumbent != nil && !improvesClusterRates(exp.incumbent, mining) &&
		(trial == nil || !trial.usedFastSite && !trial.used && !trial.usedGroupReplay && trial.replayed.planetID == 0)
}

// hasSolidMine 限定扩采设备为普通与大型固体矿机，油井和抽水站沿用订单速率。
func hasSolidMine(mines []industryplan.Mine) bool {
	return slices.ContainsFunc(mines, func(m industryplan.Mine) bool { return m.FacilityID == 2301 || m.FacilityID == 2316 })
}

// generateWithClusterMining 在同堆仍有空闲矿点时比较另一出带朝向，只有各矿种出带产能均未下降且有实际增益才替换蓝图。
func generateWithClusterMining(ctx context.Context, input ProductionRequest) (ProductionResult, error) {
	best, err := verifiedClusterMining(ctx, input)
	if err != nil {
		return ProductionResult{}, err
	}
	points := clusterPoints(&Request{}, input, best.Mining)
	if !slices.ContainsFunc(points, func(p veinPoint) bool { return p.kind != 7 && !p.occupied && p.newMiners == 0 }) {
		return best, nil
	}
	alternative := clusterMining{limit: math.MaxInt, reverse: true, incumbent: best.Mining}
	next, err := generateWithLayoutRetries(ctx, input, &alternative)
	if ctx.Err() != nil {
		return ProductionResult{}, ctx.Err()
	}
	if err == nil && next.Blueprint != "" && improvesClusterRates(best.Mining, next.Mining) {
		return next, nil
	}
	return best, nil
}

// improvesClusterRates 按物品逐一比较接出能力，防止一处的增益抵消另一种矿的损失。
func improvesClusterRates(previous, next []MiningCoverage) bool {
	delta := map[int]float64{}
	for _, row := range previous {
		delta[row.ItemID] -= row.RatePerMinute
	}
	for _, row := range next {
		delta[row.ItemID] += row.RatePerMinute
	}
	improved := false
	for _, rate := range delta {
		if rate < -1e-6 {
			return false
		}
		improved = improved || rate > 1e-6
	}
	return improved
}

// verifiedClusterMining 先核验完整扩采布局。电力、塔数或施工空间不足时，二分缩短新增矿机序列并保留通过整星核验的布局。
func verifiedClusterMining(ctx context.Context, input ProductionRequest) (ProductionResult, error) {
	all := clusterMining{limit: math.MaxInt, trimPower: true}
	result, err := generateWithLayoutRetries(ctx, input, &all)
	if err == nil || ctx.Err() != nil {
		return result, err
	}
	if input.Plan.SinglePlanet && all.placed == 0 && industryplan.IsDeferredLayoutPower(err) {
		// 本轮未追加矿机，实装超载属于当前施工合同。补电候选失败时，原合同仍走完整的两种矿路。
		return result, err
	}
	limitCause := err
	best, err := generateWithLayoutRetries(ctx, input, nil)
	if err != nil {
		return ProductionResult{}, err
	}
	low, high := 0, all.placed
	for high-low > 1 {
		trial := clusterMining{limit: low + (high-low)/2}
		next, err := generateWithLayoutRetries(ctx, input, &trial)
		if ctx.Err() != nil {
			return ProductionResult{}, ctx.Err()
		}
		if err != nil {
			high, limitCause = trial.limit, err
			continue
		}
		best, low = next, trial.limit
	}
	best.Actual.Warnings = append(best.Actual.Warnings, optionalMiningLimitNotice(low, limitCause))
	return best, nil
}

// clusterSource 保存每种已用固矿的选址缓存。矿点共采上限随设备决定，候选位置使用同一份星球占用。
type clusterSource struct {
	mine      industryplan.Mine
	owners    uint8
	infinite  bool
	exhausted bool
	search    minerSearch
}

// clusterPoints 恢复已建矿机的登记数，并只向本单使用过的同矿种、同组矿点开放扩采。
// 老快照缺少组号时，仅允许继续开采已经有真实覆盖记录的矿点；其余矿体仍参与碰撞。
func clusterPoints(req *Request, input ProductionRequest, required []MiningCoverage) []veinPoint {
	used := map[int64]uint8{}
	for _, row := range required {
		for _, id := range row.VeinIDs {
			if row.FacilityID == 2301 {
				used[id]++
			} else {
				used[id] = industryplan.MaxOrdinaryMinersPerVein
			}
		}
	}
	groupOf := make(map[int64]int64, len(input.Resources.Veins))
	groups := map[[2]int64]bool{}
	for _, vein := range input.Resources.Veins {
		groupOf[vein.ID] = vein.GroupID
		if used[vein.ID] > 0 && vein.GroupID > 0 {
			groups[[2]int64{vein.ItemID, vein.GroupID}] = true
		}
	}
	points := miningVeinPoints(req, input)
	for i := range points {
		point := &points[i]
		point.newMiners = used[point.id]
		if point.newMiners == 0 && !groups[[2]int64{point.item, groupOf[point.id]}] {
			point.occupied = true
		}
	}
	return points
}

// appendMiners 固定合同要求的采矿、制造及收发设施，再优先追加出带速率最高的可放矿机。
// 每台的带路进入本地供给塔，原订单的远程发船、交付量与燃料收支仍由原合同核验。
func (exp *clusterMining) appendMiners(ctx context.Context, req *Request, input ProductionRequest, mining []MiningCoverage, catalog *placement.Catalog) ([]MiningCoverage, error) {
	limit := exp.limit
	if stationLimit := input.Options.MiningStationLimit; stationLimit > 0 {
		for _, obj := range req.Objects {
			if obj.Building.ItemID == 2104 {
				stationLimit--
			}
		}
		limit = min(limit, stationLimit)
	}
	if limit <= 0 {
		return mining, nil
	}
	level := input.Options.Setting.BeltLv
	if level == 0 {
		level = 3
	}
	beltRate, err := transport.BeltCapacityPerMinute(level)
	if err != nil {
		return nil, err
	}
	infinite := map[int]bool{}
	for _, resource := range input.Resources.Planet.Resources {
		infinite[int(resource.ItemID)] = resource.Infinite
	}
	reach := float64(minerScanRadius)
	var sources []clusterSource
	maxOutlets := 1
	for _, mine := range input.Plan.Mines {
		if mine.FacilityID != 2301 && mine.FacilityID != 2316 {
			continue
		}
		if mine.SpeedMultiplier == 0 {
			mine.SpeedMultiplier = 1
		}
		if mine.FacilityMultiplier == 0 {
			mine.FacilityMultiplier = 1
		}
		owners := uint8(industryplan.MaxOrdinaryMinersPerVein)
		if mine.FacilityID == 2316 {
			owners = 1
			reach = max(reach, recordRadius(catalog, blueprint.Building{ItemID: 2316, ModelIndex: 256})+2)
		}
		sources = append(sources, clusterSource{mine: mine, owners: owners, infinite: infinite[mine.ItemID]})
		maxOutlets = max(maxOutlets, miningOutletCount(input.Options, mine.FacilityID))
	}
	points := clusterPoints(req, input, mining)
	neighbors := indexVeinNeighborhoods(points, reach)
	surface := newMinerSurface(*req, catalog)
	options := input.Options
	options.nearMineTowers = true
	for exp.placed < limit {
		var chosen *clusterSource
		var route []Object
		var ids []int
		var bestRate float64
		for i := range sources {
			source := &sources[i]
			if source.exhausted {
				continue
			}
			layout, covered, rate, err := findMiner(ctx, *req, options, source.mine, points, neighbors, catalog, false, math.Inf(1), 0, source.owners, &source.search, false, surface)
			if err != nil {
				return nil, err
			}
			if rate < beltRate*float64(miningOutletCount(options, source.mine.FacilityID)) {
				// 同速仍选粗格的已验结果。细扫只需为能提高接出量的位姿试接带。
				fine, fineIDs, fineRate, err := findMiner(ctx, *req, options, source.mine, points, neighbors, catalog, false, math.Inf(1), rate, source.owners, &source.search, true, surface)
				if err != nil {
					return nil, err
				}
				if fineRate > rate {
					layout, covered, rate = fine, fineIDs, fineRate
				}
			}
			if len(layout) == 0 {
				source.exhausted = true // 后面只会增加占用，矿点也只会消耗共同开采的登记名额。
				continue
			}
			if rate > bestRate {
				chosen, route, ids, bestRate = source, layout, covered, rate
			}
			if bestRate == beltRate*float64(maxOutlets) {
				break
			}
		}
		if chosen == nil {
			break
		}
		row, _, _ := recordMineCoverage(len(req.Objects), chosen.mine, route[0].First, points, ids, bestRate, chosen.infinite)
		mining = append(mining, row)
		req.Objects = append(req.Objects, route...)
		surface.add(route, catalog)
		exp.placed++
	}
	return mining, ctx.Err()
}
