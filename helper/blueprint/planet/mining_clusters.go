package planet

// 文件职责：只在本星已参与订单的固矿矿堆内追加实际可接驳的矿机。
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
	return exp.incumbent != nil && !ImprovesClusterRates(exp.incumbent, mining) &&
		(trial == nil || !trial.usedFastSite && !trial.used && !trial.usedGroupReplay && trial.replayed.planetID == 0)
}

// hasSolidMine 限定扩采设备为普通与大型固体矿机，油井和抽水站沿用订单速率。
func hasSolidMine(mines []industryplan.Mine) bool {
	return slices.ContainsFunc(mines, func(m industryplan.Mine) bool { return m.FacilityID == 2301 || m.FacilityID == 2316 })
}

// CanExpandMining 职责：判断获选工地是否还有同堆矿点或共采余量。使用：充分开发结束后按原合同筛选。
// 边界：与实际追加矿机共用矿权判断，空闲矿点不保证可以接带，塔位用尽时保留已验图。
func (base ProductionResult) CanExpandMining(input ProductionRequest) bool {
	if !input.Options.MaximizeMiningOutput || !hasSolidMine(input.Plan.Mines) ||
		input.Options.MiningStationLimit > 0 && base.StationCount >= input.Options.MiningStationLimit {
		return false
	}
	return hasClusterRoom(clusterPoints(&Request{}, input, base.Mining))
}

// MayImproveSelectedMining 职责：在获选工地重排前排除没有增益的整星施工。使用：已有完整合同蓝图、同堆仍有空点时。
// 边界：只筛选带制造区的固定大矿机合同。普通矿机可能因终版投影改变选址，凭证或候选不完整也须走完整施工。
// 逻辑流：1. 重验原合同矿路 => 2. 比较反向与无凭证满速选址 => 3. 保留按需选址后备可能产生的增益。
func (base ProductionResult) MayImproveSelectedMining(ctx context.Context, input ProductionRequest, witness *MiningWitness) bool {
	if witness == nil || !input.Options.MaximizeMiningOutput || input.Options.RequiredMiningOnly ||
		len(input.Plan.Plan.Productions) == 0 || len(base.Mining) == 0 || !fixedClusterSources(input.Plan.Mines) {
		return true
	}
	stage := industryplan.NewLayoutStageTimer(ctx)
	stage("同堆扩采可行性")
	defer stage("")
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return true
	}
	input.Options.multiBeltMining = true
	start, err := savedConstructionRequest(input, catalog)
	if err != nil {
		return true
	}
	request := start
	_, mining, applied := tryMiningWitness(WithMiningWitness(ctx, witness), &request, input, catalog)
	if !applied || mayImproveBeforeFactory(ctx, request, input, mining, base.Mining, catalog) {
		return true
	}
	// 正向失败后 Generate 还会丢弃凭证重试。反向不读凭证，按需选址只放合同矿机，仍须逐矿种比较出带量。
	ctx = WithMiningWitness(ctx, nil)
	for _, mode := range []struct{ reverse, maximize bool }{{true, true}, {false, true}, {false, false}} {
		input.Options.reverseMineHeading, input.Options.MaximizeMiningOutput = mode.reverse, mode.maximize
		request = start
		_, mining, err = placeMining(ctx, &request, input, catalog)
		if err != nil || mayImproveBeforeFactory(ctx, request, input, mining, base.Mining, catalog) {
			return true
		}
	}
	return ctx.Err() != nil
}

// fixedClusterSources 职责：核对制造和终检回退是否可能改动矿机落点。使用：提前比较扩采上限。边界：小矿机守边重试会改变采矿前缀。
func fixedClusterSources(mines []industryplan.Mine) bool {
	return hasLargeMining(mines) && !slices.ContainsFunc(mines, func(m industryplan.Mine) bool { return m.FacilityID == 2301 })
}

// mayImproveBeforeFactory 职责：判断固定矿路能否胜出或接出首台额外矿机。使用：制造与收发落位之前。
// 边界：后续只会增加障碍和占用塔位。仅在所有矿种的粗、细网格都接不出第一条带时排除追加；
// 找到一条带后即保留完整搜索，不能把空地上贪心选出的台数或产量当作上限。
func mayImproveBeforeFactory(ctx context.Context, request Request, input ProductionRequest, mining, incumbent []MiningCoverage, catalog *placement.Catalog) bool {
	if ImprovesClusterRates(incumbent, mining) {
		return true
	}
	if !input.Options.MaximizeMiningOutput {
		return false
	}
	request.Objects = slices.Clip(request.Objects)
	probe := clusterMining{limit: 1}
	_, err := probe.appendMiners(ctx, &request, input, slices.Clip(mining), catalog)
	return err != nil || ctx.Err() != nil || probe.placed != 0
}

// hasClusterRoom 职责：筛出能够继续占用的固矿点。使用：选中工地和接带前。边界：大矿机独占点已由 clusterPoints 标满。
func hasClusterRoom(points []veinPoint) bool {
	return slices.ContainsFunc(points, func(p veinPoint) bool {
		return p.kind != 7 && !p.occupied && p.newMiners < industryplan.MaxOrdinaryMinersPerVein
	})
}

// generateWithClusterMining 在同堆仍有空闲矿点时比较另一出带朝向，只有各矿种出带产能均未下降且有实际增益才替换蓝图。
func generateWithClusterMining(ctx context.Context, input ProductionRequest) (ProductionResult, error) {
	best, err := verifiedClusterMining(ctx, input)
	if err != nil || input.Options.RequiredMiningOnly {
		return best, err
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
	if err == nil && next.Blueprint != "" && ImprovesClusterRates(best.Mining, next.Mining) {
		return next, nil
	}
	return best, nil
}

// ImprovesClusterRates 职责：逐物品比较实接能力。使用：换向出带与获选工地扩采。边界：一处的增益不能抵消另一种矿的损失。
func ImprovesClusterRates(previous, next []MiningCoverage) bool {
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
	if input.Options.RequiredMiningOnly {
		// 非空的矿区策略保留合同矿机的满速选址，零限额使制造回退和补电都只处理必需工区。
		all.limit = 0
	}
	result, err := generateWithLayoutRetries(ctx, input, &all)
	if err == nil || ctx.Err() != nil {
		return result, err
	}
	if all.placed == 0 && (industryplan.IsDeferredLayoutPower(err) || industryplan.DeferFastLayoutFleet(ctx, err)) {
		// 未追加矿机时，实装缺电或机位缺口属于当前合同。先调整分工，失败仍有原合同的完整后备。
		return result, err
	}
	// 联合补电仍有同伴在核验时，避免用即将重签的旧合同反复改动采集区和工厂落点。
	industryplan.BeforeMiningRetry(ctx, err)
	if ctx.Err() != nil {
		return ProductionResult{}, ctx.Err()
	}
	if input.Options.RequiredMiningOnly {
		// 满速选址挤占必需工区时保留按需选址的后备，仍按最大化模式接通多条带路。
		return generateWithLayoutRetries(ctx, input, nil)
	}
	limitCause := err
	// 短矿路也要经过整星核验。先找可交付的扩采档，全部失败才重排原订单。
	var best ProductionResult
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
	if low == 0 {
		best, err = generateWithLayoutRetries(ctx, input, nil)
		if err != nil {
			return ProductionResult{}, err
		}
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

// clusterPoints 恢复矿机登记数，最大化时仅开放本单已用的同种同组矿点。
// 旧存档缺少组号时只允许共采已覆盖的矿点，其余矿体仍参与碰撞检查。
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
	// 已用矿堆都已采满时，不再为扩采重建整座工厂的碰撞索引。
	if !hasClusterRoom(points) {
		return mining, ctx.Err()
	}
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
			// 同速保留先接通的矿种。本轮不可能胜出的矿位无需试带，下一轮仍可重新参与。
			ceiling := beltRate * float64(miningOutletCount(options, source.mine.FacilityID))
			if bestRate >= ceiling {
				continue
			}
			layout, covered, rate, err := findMiner(ctx, *req, options, source.mine, points, neighbors, catalog, false, math.Inf(1), bestRate, source.owners, &source.search, false, surface)
			if err != nil {
				return nil, err
			}
			if rate < ceiling {
				// 同速仍选粗格的已验结果。细扫只需为能提高接出量的位姿试接带。
				fine, fineIDs, fineRate, err := findMiner(ctx, *req, options, source.mine, points, neighbors, catalog, false, math.Inf(1), max(rate, bestRate), source.owners, &source.search, true, surface)
				if err != nil {
					return nil, err
				}
				if fineRate > rate {
					layout, covered, rate = fine, fineIDs, fineRate
				}
			}
			if len(layout) == 0 {
				source.exhausted = bestRate == 0 // 只在未设胜出门槛时证明耗尽。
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
