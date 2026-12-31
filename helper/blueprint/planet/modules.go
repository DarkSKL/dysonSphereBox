package planet

// 文件职责：把整数生产模块装入真实纬带；使用：整星制造；边界：直连组合和独立块都只分配实际对外边界。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
)

type moduleTemplate struct {
	generated build.Result
	document  blueprint.Document
	err       error
	// alternative 按需将同次已通过规则的备用快照编码一次，独立块与跨星快速布局留空。
	alternative func(context.Context) moduleTemplate
}

// moduleSiteCursor 记录同一装配里同一模板已经检查的落点；该次装配的地形固定，已占空间只会增加。
type moduleSiteCursor struct {
	row, x      int
	last        error
	recheckAt   *Position // 提前退件的原落点。续扫穷尽时仍需还原该点的首项错误。
	exhausted   bool
	placedAt    Position
	certified   bool
	preferred   *Position      // 占地已变的旧落点，须按本轮几何重验。
	outOfOrder  bool           // 使用提示时保留正常逐格搜索的起点。
	offAnchor   offAnchorScope // 独立块只复用同模板、同绝对锚点的静态原版验证。
	shiftedPole bool           // 真正移动过电杆时，不能给原模板相同锚点写入快速凭据。
}

const moduleLongitudeStride = 5

type templateCacheKey struct{}

// powerDeferredRegion 只记录完整搜索因整份合同缺电而推迟的额定模板，供同次规划再次排队时识别。
type powerDeferredRegion struct {
	planetID      int64
	specification string
}

// moduleRegionHintsKey 职责：隔离本次任务的成功选区提示；使用：稳定制造块重核；边界：提示不代表落位、物流或产能已经通过。
type moduleRegionHintsKey struct{}

// moduleRegionHintKey 职责：绑定同星球同制造块的额定模板；使用：安全调整重核顺序；边界：不同块、硬件、设置和版本不共享成功区域。
type moduleRegionHintKey struct {
	planetID int64
	blockID  string
	template string
}

// WithTemplateCache 职责：在一次产业线任务中复用纯制造模板和稳定块成功选区；使用：候选修正共享；边界：每次仍重新核验星球落位、物流和产能，任务结束后释放。
func WithTemplateCache(ctx context.Context) context.Context {
	ctx = context.WithValue(ctx, templateCacheKey{}, &sync.Map{})
	ctx = context.WithValue(ctx, templateJobsKey{}, &templateJobs{})
	ctx = context.WithValue(ctx, directSiteSearchKey{}, &sync.Map{})
	return context.WithValue(ctx, moduleRegionHintsKey{}, &sync.Map{})
}

// moduleMaterialPlan 职责：按已核验的整数设备额定净收支生成独立模板；使用：同硬件需求微调时复用真实供料能力；边界：不改原计划，旧快照缺少 Capacity 时保持原需求，毛流仍保留在 Capacity 供设备端口核验。
func moduleMaterialPlan(ctx context.Context, base quant.Result, p quant.Production, index int) (quant.Result, error) {
	if p.Capacity != nil {
		if err := ctx.Err(); err != nil {
			return quant.Result{}, err
		}
		dataset, err := quant.LoadDataset(base.Dataset)
		if err != nil {
			return quant.Result{}, err
		}
		capacity, err := quant.ValidatedProductionCapacity(dataset, p)
		if err != nil {
			return quant.Result{}, err
		}
		p.OutputCount, p.PowerMW = capacity.OutputPerMinute, capacity.PowerMW
		p.ExactMachineCount, p.RoundingMargin = float64(p.MachineCount), 0
		// 与整数切片相同：乘积再除单机能力可能多出一个舍入位，不让额定模板被误判超负荷。
		if p.OutputCount/capacity.OutputPerMachinePerMinute > p.ExactMachineCount {
			p.OutputCount = math.Nextafter(p.OutputCount, 0)
		}
		p.Inputs = append([]quant.ItemRate(nil), capacity.Inputs...)
		p.Outputs = append([]quant.ItemRate(nil), capacity.Outputs...)
		capacity.Utilization = 1
		p.Capacity = capacity
	}
	return manufacturingMaterial(ctx, base, []quant.Production{p}, index)
}

// manufacturingMaterial 按该组实际生产实例重建守恒流图。同组消耗的中间品仅在仍有净余缺时占用边界。
func manufacturingMaterial(ctx context.Context, base quant.Result, rows []quant.Production, index int) (quant.Result, error) {
	plan := quant.Result{PlanID: fmt.Sprintf("%s-block-%d", base.PlanID, index), Dataset: base.Dataset, DataVersion: base.DataVersion, GameVersion: base.GameVersion, Productions: rows}
	net := map[int]float64{}
	for _, p := range rows {
		plan.MachineCount += p.MachineCount
		plan.PowerMW += p.PowerMW
		for _, v := range p.Inputs {
			net[v.ItemID] -= v.RatePerMinute
		}
		for _, v := range p.Outputs {
			net[v.ItemID] += v.RatePerMinute
		}
	}
	ids := make([]int, 0, len(net))
	for id := range net {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		if net[id] < -quant.FlowTolerance(0, 0) {
			plan.RawInputs = append(plan.RawInputs, quant.ItemRate{ItemID: id, RatePerMinute: -net[id]})
			plan.ExternalInputItemIDs = append(plan.ExternalInputItemIDs, id)
		} else if net[id] > quant.FlowTolerance(0, 0) {
			plan.Targets = append(plan.Targets, quant.Target{ItemID: id, RatePerMinute: net[id]})
		}
	}
	graph, err := quant.BuildFlowGraphContext(ctx, plan)
	plan.FlowGraph = &graph
	return plan, err
}

// moduleBoundaryPorts 职责：将额定模板边界限制到当前模块的实际净收支；使用：制造落位后的合同分配；边界：同物品多端口共享余量，零流端口仍保留供远程角色重置，缓存和设备毛流不改动。
func moduleBoundaryPorts(production quant.Production, ports []build.BoundaryPort) []build.BoundaryPort {
	net := map[int]float64{}
	for _, input := range production.Inputs {
		net[input.ItemID] -= input.RatePerMinute
	}
	for _, output := range production.Outputs {
		net[output.ItemID] += output.RatePerMinute
	}
	// 经校验的单工序额定模板中，每条独立供料带都承担同一比例的负荷。
	// 顺序填满会让首塔超收、末塔缺货。旧快照没有额定能力，端口只代表上限。
	remaining := map[int]float64{}
	if production.Capacity != nil && production.Capacity.Utilization < 1 {
		for _, port := range ports {
			if (port.Kind == "external-input") == (net[port.ItemID] < 0) {
				remaining[port.ItemID] += port.RatePerMinute
			}
		}
	}
	bounded := append([]build.BoundaryPort(nil), ports...)
	for i := range bounded {
		port := &bounded[i]
		rated, id := port.RatePerMinute, port.ItemID
		direction := 1.0
		if port.Kind == "external-input" {
			direction = -1
		}
		need := max(0, direction*net[id])
		port.RatePerMinute = min(rated, need)
		if rest := remaining[id]; need > 0 && rest > rated {
			port.RatePerMinute = min(port.RatePerMinute, need*(rated/rest))
			remaining[id] -= rated
		}
		net[id] -= direction * port.RatePerMinute
		if rated > port.RatePerMinute {
			port.RatedPerMinute = max(port.RatedPerMinute, rated)
		}
	}
	return bounded
}

// appendManufacturing 职责：遍历支持的选区装配制造模块，再反馈未落位后缀；使用：每块真实碰撞与液面校验；边界：有限候选失败不证明整星已满，也不发布半成品。
func appendManufacturing(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual, catalog *placement.Catalog) error {
	if trial := input.Options.subdivision; trial != nil {
		req.avoidFinalBelt = trial.avoidFinalBelt
	}
	rows := input.Plan.Plan.Productions
	reported := make([]int, len(rows))
	var subdivided *industryplan.FactoryPlacementError
	if !input.Plan.SinglePlanet {
		state := input.Options.subdivision
		if state != nil {
			state.quotedParts = nil
		}
		// 特定大流量工序先试窄工区；整星后置校验失败时仍试原尺寸。
		var fleet map[int]int
		if state != nil && !state.retryWhole && input.Plan.CanRelocate && !buildcore.CandidateBudgetLimited(ctx) {
			fleet = localFleetBlockSizes(rows, localContractLimits(req, input.Plan, actual), input.Options.DroneCargo, input.Options.DroneSpeed)
			fleet = industryplan.ApplyMeasuredFleetSplit(ctx, input.Plan, fleet)
		}
		if state != nil && (!state.retryWhole || state.quotedRetry) && len(state.measured) != 0 {
			if fleet == nil {
				fleet = make(map[int]int)
			}
			for row, n := range state.measured {
				if fleet[row] == 0 || n < fleet[row] {
					fleet[row] = n
				}
			}
		}
		if repair := input.Options.CompactFleet; input.Options.CompactMachineRows && repair != nil && repair.Limit > 0 {
			if !repair.matches(input.Plan) {
				return &Error{PlanetID: req.PlanetID, Code: "PLANET_FACTORY_SITE", Message: "制造工序与已验分塔依据不符"}
			}
			if fleet == nil {
				fleet = make(map[int]int)
			}
			if n := fleet[repair.Row]; n == 0 || n > repair.Limit {
				fleet[repair.Row] = repair.Limit
			}
		}
		tryLayout := state != nil && !state.retryWhole
		if tryLayout && slices.ContainsFunc(rows, func(p quant.Production) bool { return compactLabWork(p, input.Options.Setting) }) {
			state.used = true
		}
		parts, parents, err := subdivideWorks(ctx, input.Plan, input.Options.Setting, tryLayout, fleet)
		if err != nil {
			return err
		}
		if len(parents) > 0 {
			trial, local := *req, input
			local.Plan = parts
			partCounts := make([]int, len(parents))
			groups := newDirectModules(ctx, parts.Plan)
			isolateNarrowFeedWorks(groups, rows, parts.Plan.Productions, parents, fleet)
			err := appendManufacturingRows(ctx, &trial, local, actual, catalog, groups, partCounts)
			if err == nil {
				for i, parent := range parents {
					if state != nil && (fleet[parent] != 0 || retryableNarrowRecipe(rows[parent].RecipeID)) && parts.Plan.Productions[i].MachineCount < rows[parent].MachineCount {
						state.used = true
						break
					}
				}
				if state != nil && !state.quotedRetry && (input.Plan.MaterialQuote() || input.Options.repairMeasuredBlocks(ctx)) && !buildcore.CandidateBudgetLimited(ctx) {
					state.quotedParts = &quotedFleetParts{rows: parts.Plan.Productions, parents: parents, ids: parts.BlockIDs, begin: len(req.Objects), end: len(trial.Objects)}
				}
				*req = trial
				return nil
			}
			if state != nil && state.quotedRetry || input.Options.CompactMachineRows && input.Options.CompactFleet != nil && input.Options.CompactFleet.Limit > 0 {
				return err
			}
			var failed *industryplan.FactoryPlacementError
			if !errors.As(err, &failed) || ctx.Err() != nil {
				return err
			}
			prefix := *failed
			prefix.FirstUnplaced = factoryParentRow(input.Plan, parts, parents, failed.FirstUnplaced)
			if input.Options.subdivision != nil && input.Options.subdivision.usedFastSite {
				return &prefix
			}
			if prefix.FirstUnplaced >= 0 {
				subdivided = &prefix
			}
			for i, count := range partCounts {
				reported[parents[i]] += count
			}
			// 试摆仅追加实体，未通过的工区尚未登记站点、机队与端口。恢复原块再决定是否迁星。
		}
	}
	err := appendManufacturingRows(ctx, req, input, actual, catalog, newDirectModules(ctx, input.Plan.Plan), reported)
	var whole *industryplan.FactoryPlacementError
	if subdivided != nil && errors.As(err, &whole) && subdivided.FirstUnplaced > whole.FirstUnplaced {
		return subdivided
	}
	return err
}

// appendManufacturingRows 落位全部制造块；组合占地导致后续工序放不下时，原星再用独立模块复核一次。
func appendManufacturingRows(ctx context.Context, req *Request, input ProductionRequest, actual *industryplan.PlanetActual, catalog *placement.Catalog, direct directModules, reported []int) error {
	if len(input.Plan.Plan.Productions) == 0 {
		return nil
	}
	// 本次试摆只追加实体。组合工区失败后独立试摆会建立自己的占地摘要。
	req.manufacturingOccupancy = &manufacturingOccupancy{}
	defer func() { req.manufacturingOccupancy = nil }()
	parallel := 2
	if input.Options.Profile == "low" {
		parallel = 1
	}
	var boundary []build.BoundaryPort
	// 使用生成器公开的选区，才能同时保留目标纬带及邻带扩展许可；先覆盖各区中心，再探测边缘。
	regions := build.DensityLatitudeOptions()
	sort.SliceStable(regions, func(i, j int) bool {
		return regions[i].Position == "center" && regions[j].Position != "center"
	})
	templates, ok := ctx.Value(templateCacheKey{}).(*sync.Map)
	if !ok {
		templates = &sync.Map{}
	}
	hints, _ := ctx.Value(moduleRegionHintsKey{}).(*sync.Map)
	cursors := map[string]*moduleSiteCursor{}
	// 单块也可迁往其他建设星。初筛遗漏的纬带仍由原合同的中心档与全纬区后备复查。
	relocatable := input.Plan.CanRelocate && !input.Plan.SinglePlanet
	// 被其他星的退件中断时只保留同占地、同搜索起点的精确记录。
	// 换占地后的优先落点和纬带提示等本轮试摆结束再发布，避免由中断时机改变新塔的位置。
	var pendingRegions map[moduleRegionHintKey]string
	if relocatable && industryplan.ConcurrentLayout(ctx) {
		published := &atomic.Bool{}
		req.manufacturingOccupancy.published = published
		pendingRegions = make(map[moduleRegionHintKey]string)
		defer func() {
			if ctx.Err() == nil {
				published.Store(true)
				for key, region := range pendingRegions {
					hints.Store(key, region)
				}
			}
		}()
	}
	singleBlockTrial := relocatable && len(input.Plan.Plan.Productions) == 1
	input.Options.firstVerifiedLayout = relocatable || input.Plan.CenterRegionsOnly || input.Options.CompactMachineRows && !input.Plan.SinglePlanet
	// 原星低纬试摆仍给出真实前缀。整份电力合同已不可能供电时，不为它新建高纬模板。
	powerFloor := 0.
	if !input.Plan.SinglePlanet {
		powerFloor = measuredSourceLoad(*req).shortfall(input.Plan, input.Options.Setting.InserterLv)
	}
	// 中心档遇到空间限制时，分工层还会恢复原星的全纬区合同。已欠电的合同先按原时窗取实物前缀。
	centerTrial := input.Plan.CenterRegionsOnly && !input.Plan.SinglePlanet && powerFloor == 0
	quickCenterTiers := 2
	if receivers := input.Plan.Photons; receivers != nil && receivers.Count > 0 && powerFloor == 0 {
		// 接收器在制造前占地。实档的前两档都被挡住，试到第四档仍可在原星留下十二块工序。
		quickCenterTiers = 4
	}
	// 完整搜索按序比较所有候选。只并行其中的独立装配，限时时窗、低算力和单星仍用原槽数。
	independentWorkers := parallel
	if !relocatable && !input.Plan.SinglePlanet && parallel > 1 && search.Controlled(ctx) && !buildcore.CandidateBudgetLimited(ctx) {
		independentWorkers = min(8, runtime.GOMAXPROCS(0))
	}
	initialObjects, initialVersion := len(req.Objects), req.GameVersion
	jobs, _ := ctx.Value(templateJobsKey{}).(*templateJobs)
	limited := buildcore.CandidateBudgetLimited(ctx)
	fastPlan := fastSiteFirstPass(input, direct, parallel, powerFloor, limited)
	reuseDirect := reuseDirectOnRepair(input, limited)
	pairFirst := !fastPlan && !limited && pairFirstSitePass(input, parallel, powerFloor > 0)
	singleVerified := direct != nil && singleVerifiedSitePass(input, parallel, limited)
	var placementKey manufacturingPlacementKey
	replayPrefix := manufacturingPrefixEnabled(ctx)
	if probe := input.Options.compactProbe; probe != nil {
		probe.splits = nil
	}
	repeatSplit := input.Options.movingCompactModule() && input.Options.CompactFleet.Mine != nil && len(input.Options.CompactFleet.Mine.Splits) > 0
	if !repeatSplit && jobs != nil && input.Options.subdivision != nil && req.avoidFinalPole == nil && req.avoidFinalBelt == nil {
		keyStart := time.Now()
		placementKey = manufacturingPlacementInput(ctx, req, input, direct, parallel, independentWorkers, quickCenterTiers, powerFloor > 0)
		jobs.placementKeyNS.Add(time.Since(keyStart).Nanoseconds())
		if placementKey.planetID != 0 {
			if saved, hit := jobs.placements.lookup(placementKey, req.Objects); hit {
				if err := search.Checkpoint(ctx); err != nil {
					return err
				}
				jobs.placementHits.Add(1)
				jobs.placementBlocks.Add(int64(len(input.Plan.Plan.Productions)))
				jobs.placementObjects.Add(int64(saved.objectCount))
				req.Objects = saved.objects
				req.GameVersion = saved.version
				trial := input.Options.subdivision
				trial.used = trial.used || saved.usedSubdivision
				trial.usedFastSite = trial.usedFastSite || saved.usedFastSite
				trial.replayed = saved.key
				for index, row := range input.Plan.Plan.Productions {
					if row.MachineCount > reported[index] {
						trial.reportPlaced(ctx, row.MachineCount-reported[index])
						reported[index] = row.MachineCount
					}
				}
				return finishManufacturing(req, input, actual, saved.boundary, saved.directGroups, saved.directItems)
			}
			jobs.placementMisses.Add(1)
		}
	}
	occupied := manufacturingObstacles(req, catalog, input.Plan.MaterialQuote())
	directGroups := 0
	directItems := map[int]bool{}
	largeDirect := input.Plan.Plan.MachineCount > directModuleMachines
	var localLimits map[int]*localCargoLimit
	// 不能根据同一合同连续改派时，先验原直连，避免额外的独立端口引发提前换档。
	separateSupply := (fastPlan || reuseDirect) && input.Plan.MaterialQuote() && industryplan.CanReassignFleet(ctx)
	if (singleVerified || fastPlan || separateSupply) && input.Options.DroneCargo > 0 && input.Options.DroneSpeed > 0 {
		localLimits = localContractLimits(req, input.Plan, actual)
	}
	misses := directSiteSearch(ctx, input, pairFirst)
	if misses != nil && req.avoidFinalBelt != nil {
		// 该次避让产生的直连退件不消耗正常搜索的机会。
		local := &atomic.Int32{}
		local.Store(misses.Load())
		misses = local
	}
	trial := input.Options.subdivision
	probeForks := trial != nil && trial.probeForks
	if (singleVerified || pendingRegions != nil || probeForks) && misses != nil {
		// 采用不同形状后，后续工区的退件只属于这一轮。原档重试从原来未被快试改写的额度开始。
		baseline := misses
		before := baseline.Load()
		misses = &atomic.Int32{}
		misses.Store(before)
		defer func() {
			if probeForks && trial.changedFork {
				return
			}
			if singleVerified && !trial.usedFastSite || !singleVerified && ctx.Err() == nil {
				baseline.CompareAndSwap(before, misses.Load())
			}
		}()
	}
	coldPairs := 0
	var ahead *directTemplateAhead
	placedRows := make([]bool, len(input.Plan.Plan.Productions))
	prefixRows, prefixItems := 0, 0
	if replayPrefix && placementKey.planetID != 0 && trial != nil && !trial.retryFastSite && !trial.retryGroupReplay && !trial.retryWhole && powerFloor == 0 {
		if saved, ok := replayManufacturingPrefix(ctx, req, input, &jobs.placements, placementKey, &occupied, catalog, &boundary); ok {
			prefixRows, prefixItems = saved.prefix.rows, saved.directItems
			trial.usedGroupReplay = true
			trial.used = trial.used || saved.usedSubdivision
			directGroups = saved.directGroups
			// 新尾部先独立接料，不能把已复放的块重新组成新的直连组。
			direct = nil
			jobs.placementHits.Add(1)
			jobs.placementPrefixes.Add(1)
			jobs.placementBlocks.Add(int64(prefixRows))
			jobs.placementObjects.Add(int64(len(saved.objects)))
		}
	}
	if !fastPlan && !reuseDirect && relocatable && direct != nil && largeDirect && parallel > 1 && runtime.GOMAXPROCS(0) >= 8 && !buildcore.CandidateBudgetLimited(ctx) {
		aheadCtx, cancel := context.WithCancel(ctx)
		ahead = &directTemplateAhead{ctx: aheadCtx}
		defer func() {
			cancel()
			if ahead.done != nil {
				<-ahead.done
			}
		}()
	}
	cacheDirect := jobs != nil && trial != nil && !trial.retryGroupReplay &&
		len(placedRows) >= 8 && powerFloor == 0 && input.Resources.SHA256 != "" &&
		!buildcore.CandidateBudgetLimited(ctx)
	placedMachines := 0
	reserve := func(count int, group ...int) {
		if cap(req.Objects)-len(req.Objects) >= count {
			return
		}
		machines := placedMachines
		for _, i := range group {
			machines += input.Plan.Plan.Productions[i].MachineCount
		}
		req.Objects = reserveManufacturing(req.Objects, initialObjects, count, machines, input.Plan.Plan.MachineCount)
	}
	markPlaced := func(index int) {
		placedRows[index] = true
		count := input.Plan.Plan.Productions[index].MachineCount
		placedMachines += count
		if count > reported[index] {
			input.Options.subdivision.reportPlaced(ctx, count-reported[index])
			reported[index] = count
		}
	}
	for i := 0; i < prefixRows; i++ {
		markPlaced(i)
	}
	for index, production := range input.Plan.Plan.Productions {
		if err := search.Checkpoint(ctx); err != nil {
			return err
		}
		if placedRows[index] {
			continue
		}
		groups := direct.groups(index, placedRows, input.Plan.Plan.Productions)
		preferredPair := pairFirst && preferSiblingPair(direct, groups, input.Plan.Plan.Productions) &&
			!hasFastSiteDirectTemplate(ctx, input, groups[0], parallel, regions[0], templates)
		if probeForks && preferForkPair(ctx, input, direct, groups, parallel, regions[0], templates) {
			preferredPair, trial.changedFork = true, true
		}
		if preferredPair {
			groups[0], groups[1] = groups[1], groups[0]
		}
		for groupIndex, group := range groups {
			// 多路合供仍要跨星补料时，报价先保留各自的带口。不能因为同批工地
			// 被中止时少生成了一张独立图，就在不同工地间传播另一种直连布局。
			if fastPlan && relocatable && input.Plan.Plan.MachineCount >= fastSiteMinMachines && input.Plan.MaterialQuote() &&
				incompleteParallelFeed(input.Plan.Plan.Productions, group, localLimits) {
				trial.usedFastSite = true
				continue
			}
			var seal placedDirectKey
			if cacheDirect {
				seal = directPlacementSeal(input, group, parallel, regions[0])
				if saved, ok := jobs.directPlacements.replay(ctx, seal, req, occupied, catalog); ok {
					trial.usedFastSite = trial.usedFastSite || preferredPair && groupIndex == 0
					reserve(len(saved.objects), group...)
					attachManufacturing(req, saved.objects, saved.ports, saved.version, &occupied, catalog, &boundary)
					trial.usedGroupReplay = true
					jobs.placementHits.Add(1)
					jobs.placementBlocks.Add(int64(len(group)))
					jobs.placementObjects.Add(int64(len(saved.objects)))
					directGroups++
					for _, item := range saved.internalItems {
						directItems[item] = true
					}
					for _, member := range group {
						markPlaced(member)
					}
					// 工区回放无需启动新求解，保留本轮已经用过的直连尝试额度。
					if ahead != nil && (misses == nil || misses.Load() < 2) {
						ahead.prepare(input, direct, placedRows, index+1, parallel, regions[0], templates)
					}
					break
				}
			}
			attemptMisses := misses
			short := false
			if singleVerified && largeDirect && len(group) > 2 &&
				!hasFastSiteDirectTemplate(ctx, input, group, parallel, regions[0], templates) {
				// 大型单星的相邻工序会反复组成不同的满额大组。首轮先试同一分支的双行，
				// 整星退件由 retryFastSite 恢复全部原组，已验大组仍可直接使用。
				trial.usedFastSite = true
				continue
			}
			// 双行仍需分流或补料时，先试独立带口。其它星的直连模板只证明形状可用，原星落点回放仍优先。
			separate := separateSupply && sharedPartialPair(input.Plan.Plan.Productions, group, localLimits)
			if (fastPlan || reuseDirect) && (fastPlan && separate || !hasFastSiteDirectTemplate(ctx, input, group, parallel, regions[0], templates)) {
				// 同星重摆优先复用已验图，只给这类分叉恢复限时快试。
				if reuseDirect && !separate {
					continue
				}
				trial.usedFastSite = trial.usedFastSite || fastPlan
				if len(group) != 2 || coldPairs >= fastSiteColdPairs {
					continue
				}
				if fastPlan && independentPairAvailable(ctx, templates, input, group, parallel, regions[0]) {
					// 两套独立图先入缓存不代表分塔派机后仍能用原机组供电。
					// 重复支路只占一次原有直连机会，实际模板逐份按完整流量核验。
					if separate || !industryplan.InterruptedFactoryQuote(ctx) ||
						parallelCoProductFeed(input.Plan.Plan.Productions, group, localLimits) ||
						!direct.repeatedPair(group, placedRows, input.Plan.Plan.Productions) {
						continue
					}
				}
				// 先按组合顺序选定要试的双行，再决定带口形式，避免把本组名额转给后续陌生组合。
				coldPairs++
				if fastPlan && (separate || parallelCoProductFeed(input.Plan.Plan.Productions, group, localLimits)) {
					continue
				}
				short = true
				attemptMisses = nil
			}
			var objects []Object
			var template moduleTemplate
			var err error
			if singleVerified && len(group) == 2 && (misses == nil || misses.Load() < 2) &&
				!hasFastSiteDirectTemplate(ctx, input, group, parallel, regions[0], templates) {
				// 只换当前双行的模板选优方式，不提前拆整组，亦不消耗该组原模板与备用形状的完整机会。
				quick := input
				quick.Options.firstVerifiedLayout = true
				quickCtx, stop := context.WithTimeoutCause(ctx, fastSitePairWindow, errFastSitePairWindow)
				var quickErr error
				objects, template, quickErr = placeDirectModules(quickCtx, *req, quick, group, parallel, regions[0], occupied, catalog, templates, cursors, nil, true)
				stop()
				if err := ctx.Err(); err != nil {
					return err
				}
				if quickErr != nil {
					objects = nil
				}
				if len(objects) > 0 {
					trial.usedFastSite = true
					if misses != nil {
						misses.Store(0)
					}
				} else if largeDirect {
					// 同一冷组合快试刚退回，先把本行独立落位，完整时窗留给整星后备。
					trial.usedFastSite = true
					if misses != nil {
						misses.Add(1)
					}
					continue
				}
			}
			retryPair := false
			if len(objects) == 0 {
				buildCtx, cancel := ctx, func() {}
				if short {
					buildCtx, cancel = context.WithTimeoutCause(ctx, fastSitePairWindow, errFastSitePairWindow)
				}
				objects, template, err = placeDirectModules(buildCtx, *req, input, group, parallel, regions[0], occupied, catalog, templates, cursors, attemptMisses, short)
				retryPair = fastPlan && short && len(objects) == 0 && retryTailPair(ctx, buildCtx, group, input.Plan.Plan.Productions, template.err)
				cancel()
			}
			if retryPair {
				// 直连首轮的局部时窗耗尽。按同一工区和原模板复核，不挪用下一组的快试机会。
				objects, template, err = placeDirectModules(ctx, *req, input, group, parallel, regions[0], occupied, catalog, templates, cursors, nil, false)
			}
			if err != nil && short && ctx.Err() == nil {
				continue
			}
			if err != nil {
				return err
			}
			if len(objects) == 0 {
				continue
			}
			if preferredPair && groupIndex == 0 {
				trial.usedFastSite = true
			}
			if seal.planet != 0 && !trial.usedFastSite {
				jobs.directPlacements.remember(seal, objects, template)
			}
			summary := template.generated.LogisticsSummary
			reserve(len(objects), group...)
			attachManufacturing(req, objects, summary.ExternalPorts, template.document.GameVersion, &occupied, catalog, &boundary)
			directGroups++
			for _, lane := range summary.Lanes {
				if lane.InternalConnected {
					directItems[lane.ItemID] = true
				}
			}
			for _, member := range group {
				markPlaced(member)
			}
			if ahead != nil {
				ahead.prepare(input, direct, placedRows, index+1, parallel, regions[0], templates)
			}
			break
		}
		if placedRows[index] {
			continue
		}
		material, err := moduleMaterialPlan(ctx, input.Plan.Plan, production, index)
		if err != nil {
			return err
		}
		placed, deferredRegions, deferredPower := false, false, false
		var last error
		blockOptions := input.independentOptions(material)
		identity, err := independentTemplateIdentity(material, blockOptions.manufacturingSettings(), parallel)
		if err != nil {
			return err
		}
		ordered := regions
		var hintKey moduleRegionHintKey
		if hints != nil && index < len(input.Plan.BlockIDs) && input.Plan.BlockIDs[index] != "" {
			hintKey = moduleRegionHintKey{planetID: req.PlanetID, blockID: input.Plan.BlockIDs[index], template: identity}
			if preferred, found := hints.Load(hintKey); found {
				for i, region := range regions {
					if region.Value == preferred && i > 0 {
						ordered = append([]build.DensityLatitudeOption(nil), regions...)
						copy(ordered[1:i+1], ordered[:i])
						ordered[0] = region
						break
					}
				}
			}
		}
		place := func(placeCtx context.Context, template moduleTemplate, key string, region build.DensityLatitudeOption, verifiedTrial bool) (bool, error) {
			generated, document := template.generated, template.document
			if generated.SurfacePlan == nil || generated.LogisticsSummary == nil {
				return false, fmt.Errorf("制造模块缺少纬度或物流核验")
			}
			cursor := cursors[key]
			if cursor == nil {
				cursor = &moduleSiteCursor{}
				if jobs != nil && !buildcore.CandidateBudgetLimited(ctx) {
					cursor.offAnchor = offAnchorScope{&jobs.offAnchorProofs, input.Resources.SHA256, input.Resources.Tick}
				}
				cursors[key] = cursor
			}
			recordSite := resumeModuleSite(templates, *req, input.Resources, template, index, input.Plan.BlockIDs, cursor, input.Options.reverseMineHeading)
			objects, err := placeManufacturingTemplate(placeCtx, *req, document, generated.SurfacePlan.AnchorLatitudeGrid, region, fmt.Sprintf("制造模块 %d", index+1), cursor, occupied, catalog)
			if placeCtx.Err() != nil {
				return false, placeCtx.Err()
			}
			// 不将快直连造成的新占地提示写回原档。此前原工区的成功提示仍可读取。
			originalSite := req.avoidFinalBelt == nil && !verifiedTrial && (!input.Plan.SinglePlanet || trial == nil || !trial.usedFastSite)
			if originalSite && recordSite != nil {
				recordSite(len(objects) > 0)
			}
			if err != nil {
				last = err
			}
			if len(objects) == 0 {
				return false, nil
			}
			reserve(len(objects), index)
			attachManufacturing(req, objects, moduleBoundaryPorts(production, generated.LogisticsSummary.ExternalPorts), document.GameVersion, &occupied, catalog, &boundary)
			if originalSite && hintKey.blockID != "" {
				if pendingRegions != nil {
					pendingRegions[hintKey] = region.Value
				} else {
					hints.Store(hintKey, region.Value)
				}
			}
			markPlaced(index)
			return true, nil
		}
		rotatedSingle, exhaustedSingleRotations := false, false
		trySingleRotation := func(source moduleTemplate) bool {
			if !singleVerified || rotatedSingle {
				return false
			}
			rotatedSingle = true
			// 赤道同额定形状已经实摆失败。只短试中纬中心，原纬区列表、缓存和时窗不改动。
			rotateCtx, stop := search.WithActiveTimeout(ctx, 3*time.Second)
			defer stop()
			before := last
			defer func() { last = before }()
			for _, target := range equatorialPlacementRegions(ordered, false) {
				key := templateBuildKey{target.Value + "/" + identity, independentWorkers, "independent"}
				// 不能为了旋转去越过本应先实摆且已有原生形状的纬区。
				if rotateCtx.Err() != nil || hasVerifiedTemplate(rotateCtx, templates, key) {
					return false
				}
				shape, cursorKey := cachedModuleRotation(rotateCtx, templates, source, regions[0].Value, target)
				if cursorKey == "" {
					continue
				}
				if moved, _ := place(rotateCtx, shape, cursorKey, target, true); moved {
					trial.usedFastSite = true
					return true
				}
			}
			exhaustedSingleRotations = rotateCtx.Err() == nil
			return false
		}
		triedEquatorialRegions, equatorialUnplaced, triedSubdivision := false, false, false
		// 单星和可迁星首轮共用同一机位预判。只拆独立块，避免打断已接通的直连带。
		canSplitFast := (singleVerified || fastPlan) && production.Capacity != nil && production.MachineCount > 16
		crowded := func(shape moduleTemplate) bool {
			return canSplitFast && !triedSubdivision && len(localLimits) > 0 && shape.generated.LogisticsSummary != nil &&
				crowdedModuleTower(moduleBoundaryPorts(production, shape.generated.LogisticsSummary.ExternalPorts), localLimits, input.Options.DroneCargo, input.Options.DroneSpeed)
		}
		tryFastSplit := func() bool {
			if triedSubdivision || !canSplitFast {
				return false
			}
			var bands []build.DensityLatitudeOption
			if singleVerified {
				bands = subdivisionBands(ordered)
			}
			divided, ok := placeSubdividedModule(ctx, req, input, index, independentWorkers, regions[0], catalog, templates, &boundary, bands...)
			// 可迁星的赤道尝试未摆齐时，原有中纬分块机会仍须保留。
			triedSubdivision = singleVerified || ok
			if ok {
				occupied, trial.usedFastSite = divided, true
				markPlaced(index)
			}
			return ok
		}
		var timedRegion build.DensityLatitudeOption
		trySubdivision := func(region build.DensityLatitudeOption) bool {
			if triedSubdivision || powerFloor > 0 || input.Plan.SinglePlanet || trial == nil || trial.retryWhole ||
				production.Capacity == nil || production.MachineCount <= 16 || buildcore.CandidateBudgetLimited(ctx) {
				return false
			}
			triedSubdivision = true
			divided, ok := placeSubdividedModule(ctx, req, input, index, parallel, region, catalog, templates, &boundary)
			if ok {
				occupied = divided
				trial.used = true
				input.Options.compactProbe.noteSplit(index, region.Value, identity)
				markPlaced(index)
			}
			return ok
		}
		// 热缓存新增了整块模板也不得影响已验分块的优先顺序。失败仍按原先的完整区域列表搜索。
		if repeatSplit {
			if preferred := input.Options.CompactFleet.splitRegion(index, identity); preferred != "" {
				for _, region := range ordered {
					if region.Value == preferred {
						placed = trySubdivision(region)
						break
					}
				}
			}
		}
		for _, region := range ordered {
			if placed {
				break
			}
			if err := search.Checkpoint(ctx); err != nil {
				return err
			}
			// 可迁星的中纬试摆在单带和邻带之间分配短时窗。中心档继续完整核验前三纬区，原星全纬区后备重新搜索限时失败的模板。
			timedTrial := singleBlockTrial || relocatable && region.Tier >= 2 || centerTrial && region.Tier > 3
			key := fmt.Sprintf("%s/%s", region.Value, identity)
			var reusableTrialKey string
			value, cached := templates.Load(key)
			generateCtx := ctx
			if input.Plan.CenterRegionsOnly && !cached {
				// 初筛已经生成的合规模板可以在本轮重新选址。初筛超时与完整纬区选优各自缓存。
				if quick, found := templates.Load("relocate/" + key); found && quick.(moduleTemplate).err == nil {
					value, cached = quick, true
				}
				key = "center/" + key
				if !cached {
					value, cached = templates.Load(key)
				}
			}
			if relocatable && !cached {
				// 首轮采用独立模板原有的选优时窗；父任务随时可取消，模块之间继续检查暂停。
				// 其成败单独缓存，完整后备搜索依然拥有所有模板、纬区及可恢复的时窗。
				// 完整选区曾因缺电推迟的纬区，当前仍缺电时保留补电后备。其他缺少的形状仍可触发原星完整搜索。
				_, postponed := templates.Load(powerDeferredRegion{req.PlanetID, key})
				if postponed && powerFloor > 0 {
					deferredPower = true
				} else {
					deferredRegions = true
				}
				key = "relocate/" + key
				value, cached = templates.Load(key)
				generateCtx = search.WithControl(ctx, nil)
			}
			if timedTrial && !cached {
				// 成功形状可共享，限时失败只在同一试摆档复用。原星完整搜索仍有自己的时窗和缓存。
				reusableTrialKey = key
				key = "timed-trial/" + key
				value, cached = templates.Load(key)
				deferredRegions = deferredRegions || centerTrial
			}
			// 欠电的完整合同仍先尝试中纬中心。堆叠研究站在第四纬区有能保住同星上下游的真实落点。
			if !cached && input.Plan.CenterRegionsOnly && powerFloor == 0 && (region.Position != "center" || region.Tier >= 5) {
				deferredRegions = true
				continue
			}
			postpone := relocatable && (region.Position != "center" || region.Tier > quickCenterTiers) ||
				!relocatable && powerFloor > 0 && (region.Position != "center" || region.Tier >= 5)
			// 为某一纬区重新布置带路之前，先在南北两侧试放本轮已有的赤道工区。
			// 同一块的每种形状仍按目标纬区逐栋核验；全都放不下时继续搜索原生模板。
			if !triedEquatorialRegions && !input.Plan.SinglePlanet && region.Position == "center" && region.Tier >= 2 && region.Tier <= 4 && (!cached || value.(moduleTemplate).err != nil) {
				for _, target := range equatorialPlacementRegions(ordered, req.wet != nil || len(input.Resources.Buildings) > 0) {
					shape, cursorKey := cachedRegionRotation(ctx, templates, "equator", target, identity)
					if cursorKey == "" {
						continue
					}
					triedEquatorialRegions = true
					if target.Tier == 1 {
						// 赤道半环里的转动仍可在整个同档陆面试摆，下次按赤道原区恢复选址。
						target = regions[0]
					}
					placed, err = place(ctx, shape, cursorKey, target, false)
					if err != nil {
						return err
					}
					if placed {
						break
					}
				}
				if placed {
					break
				}
			}
			if postpone && !cached {
				if !relocatable {
					templates.Store(powerDeferredRegion{req.PlanetID, key}, struct{}{})
					deferredPower = true
				}
				continue
			}
			// 中高纬还可用同档对侧的实图，两个形状都放不下时继续原生搜索。
			if relocatable && region.Position == "center" && region.Tier > 2 && (!cached || value.(moduleTemplate).err != nil) {
				if shape, cursorKey := oppositeModuleTemplate(ctx, templates, regions, region, identity); cursorKey != "" {
					placed, err = place(ctx, shape, cursorKey, region, false)
					if err != nil {
						return err
					}
					if placed {
						break
					}
				}
			}
			if !cached && !relocatable && !input.Plan.SinglePlanet && !input.Plan.CenterRegionsOnly {
				// 先用已通过完整实体规则的试摆模板检查当前真实落点。放不下时，本纬区仍生成完整后备形状。
				for _, prefix := range []string{"center/", "relocate/"} {
					if verified, found := templates.Load(prefix + key); found && verified.(moduleTemplate).err == nil {
						placed, err = place(ctx, verified.(moduleTemplate), prefix+key, region, false)
						if err != nil {
							return err
						}
						break
					}
				}
				if placed {
					break
				}
			}
			// 赤道整块未能实际落位，先在待试中纬寻找两个半块。高纬后备优先利用赤道余地。
			splitBeforeNative := relocatable && region.Tier == 2 && equatorialUnplaced && (!cached || value.(moduleTemplate).err != nil)
			if region.Position == "center" && (splitBeforeNative || region.Tier >= 3 && !cached) {
				splitRegion := regions[0]
				if splitBeforeNative {
					splitRegion = region
				}
				if trySubdivision(splitRegion) {
					placed = true
					break
				}
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			if !cached && relocatable && parallel > 1 && region.Value == regions[0].Value && largeDirect && misses.Load() >= 2 && !buildcore.CandidateBudgetLimited(ctx) {
				// 大厂的直连组合已经回退，优先并行准备接下来的独立赤道模板。真实占地仍逐块、按原顺序核验。
				prepareIndependentBatch(generateCtx, templates, input, parallel, region, index, placedRows, key, material)
				value, cached = templates.Load(key)
			}
			equator := region.Value == regions[0].Value
			midCenter := region.Position == "center" && region.Tier >= 2 && region.Tier <= 4
			if singleVerified && (equator || midCenter) && !cached &&
				!hasVerifiedTemplate(ctx, templates, templateBuildKey{key, independentWorkers, "independent"}) {
				// 赤道先取首个合规图。中纬需要换形时，先在已验证的候选里限时选优。
				// 两种试摆各用独立形状键，任一未落位仍在同一个纬区完整搜索。
				quick, quickKey, window := blockOptions, "single-verified/"+key, singleVerifiedBlockWindow
				if equator {
					quick.firstVerifiedLayout = true
				} else {
					quick.settleVerifiedLayout = true
					quickKey, window = "single-settled/"+key, 2*initialTemplateWindow
				}
				quickCtx, stop := search.WithActiveTimeout(ctx, window)
				var shape moduleTemplate
				if value, found := templates.Load(quickKey); found {
					noteTemplateHit(ctx)
					shape = value.(moduleTemplate)
				} else {
					shape = cachedIndependentTemplate(quickCtx, templates, quickKey, quickKey, quick, material, independentWorkers, region, false, false)
				}
				if equator && shape.err == nil && quickCtx.Err() == nil && crowded(shape) {
					stop()
					if tryFastSplit() {
						placed = true
						break
					}
					quickCtx, stop = search.WithActiveTimeout(ctx, window)
				}
				priorFailure := last
				knownUnplaced := false
				if shape.err == nil && quickCtx.Err() == nil {
					var placementErr error
					placed, placementErr = place(quickCtx, shape, quickKey, region, true)
					knownUnplaced = !placed && placementErr == nil && quickCtx.Err() == nil && cursors[quickKey].exhausted
				}
				stop()
				if err := ctx.Err(); err != nil {
					return err
				}
				if placed {
					trial.usedFastSite = true
					break
				}
				if equator && knownUnplaced {
					if trySingleRotation(shape) {
						placed = true
						break
					}
					// 原块已用尽赤道落点及同形迁纬，才短试把额定整数设备放到不同中心纬带。
					// 装不齐时本纬区、原形状和整星后备都不改变。
					if exhaustedSingleRotations && tryFastSplit() {
						placed = true
						break
					}
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				last = priorFailure
			}
			var template moduleTemplate
			if cached {
				noteTemplateHit(ctx)
				template = value.(moduleTemplate)
			}
			if !cached {
				successKey := key
				if reusableTrialKey != "" {
					successKey = reusableTrialKey
				}
				template = cachedIndependentTemplate(generateCtx, templates, key, successKey, blockOptions, material, independentWorkers, region, timedTrial, false)
				// 多个工作区共享内存预算。执行器拒绝派发时回到原并发核验，不能把资源限额记作纬区无解。
				var execution *blueprint.Error
				if independentWorkers > parallel && ctx.Err() == nil && errors.As(template.err, &execution) && execution.Code == "GEN_E_WORKFLOW" {
					template = cachedIndependentTemplate(generateCtx, templates, key, successKey, blockOptions, material, parallel, region, timedTrial, false)
				}
				if reusableTrialKey != "" {
					key = reusableTrialKey
				}
			}
			if template.err != nil {
				if err := ctx.Err(); err != nil {
					return err
				}
				last = template.err
				if relocatable && region.Position == "center" && region.Tier <= 2 && region.Tier > timedRegion.Tier && templateTimedOut(last) {
					timedRegion = region
				}
				continue
			}
			if equator && crowded(template) && tryFastSplit() {
				placed = true
				break
			}
			placed, err = place(ctx, template, key, region, false)
			if err != nil {
				return err
			}
			if placed {
				break
			}
			if region.Value == regions[0].Value {
				equatorialUnplaced = true
				if cursors[key].exhausted && trySingleRotation(template) {
					placed = true
					break
				}
				if err := ctx.Err(); err != nil {
					return err
				}
			}
		}
		if !placed && timedRegion.Value != "" {
			// 整块模板耗尽时窗并不能证明原星没有空地。所有原选区都已试过后，用同一合同再实摆一次半块。
			if err := search.Checkpoint(ctx); err != nil {
				return err
			}
			placed = trySubdivision(timedRegion)
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if !placed {
			message := fmt.Sprintf("第 %d 个制造模块在本轮选区与落点候选中未能完成放置", index+1)
			if last != nil {
				message += "：" + last.Error()
			}
			minimumMW := 0.
			if deferredPower && !deferredRegions {
				minimumMW = powerFloor
				message += fmt.Sprintf("。本合同至少需 %.3f MW，已规划 %.3f MW，补电或重新分工后再试其余纬区", powerFloor, input.Plan.Power.PowerMW+input.Plan.Power.ExternalGridMW)
			}
			failure := &industryplan.FactoryPlacementError{
				FirstUnplaced: index, TemplateTimedOut: timedRegion.Value != "",
				DeferredTemplates: reuseDirect, DeferredRegions: deferredRegions || deferredPower,
				MinimumPowerMW: minimumMW,
				Err:            &Error{PlanetID: req.PlanetID, Item: production.MainItemID, Code: "PLANET_FACTORY_SITE", Message: message},
			}
			if prefixRows > 0 || directGroups == 0 || trial != nil && trial.usedFastSite {
				return failure
			}
			req.Objects, req.GameVersion = req.Objects[:initialObjects], initialVersion
			err := appendManufacturingRows(ctx, req, input, actual, catalog, nil, reported)
			if independent, ok := err.(*industryplan.FactoryPlacementError); ok && independent.FirstUnplaced < index {
				return failure // 回传两个真实试摆中保留工序较多的前缀。
			}
			return err
		}
	}
	if placementKey.planetID != 0 && ctx.Err() == nil && !trial.changedFork {
		var prefix manufacturingPrefix
		if replayPrefix {
			prefix = manufacturingPrefixInput(input, len(input.Plan.Plan.Productions))
		}
		trial.stageManufacturingPlacement(ctx, &jobs.placements, placementKey, req.Objects[initialObjects:], boundary, req.GameVersion, directGroups, prefixItems+len(directItems), fastPlan, prefix)
	}
	return finishManufacturing(req, input, actual, boundary, directGroups, prefixItems+len(directItems))
}

// templateTimedOut 检查纯模板合并回执的所有候选，识别单条或多条路由中的限时退件。
func templateTimedOut(err error) bool {
	switch issue := err.(type) {
	case *blueprint.Error:
		return issue.Code == "GEN_E_TIMEOUT"
	case interface{ Unwrap() []error }:
		return slices.ContainsFunc(issue.Unwrap(), templateTimedOut)
	case interface{ Unwrap() error }:
		return templateTimedOut(issue.Unwrap())
	}
	return false
}

// stageManufacturingPlacement 只在整星终检后发布快试结果及跨档前缀；普通精确合同保留原准入，重用同一次编码。
func (trial *moduleSubdivision) stageManufacturingPlacement(ctx context.Context, cache *manufacturingPlacementCache, key manufacturingPlacementKey, objects []Object, boundary []build.BoundaryPort, version string, groups, items int, fastPlan bool, prefix manufacturingPrefix) {
	needsFinal := fastPlan || trial.usedFastSite || trial.usedGroupReplay
	entry := manufacturingPlacementRecord(ctx, key, objects, boundary, version, groups, items, trial.used, trial.usedFastSite)
	if entry == nil || ctx.Err() != nil {
		return
	}
	if (needsFinal || prefix.rows > 0) && cache.holdPrepared(entry) {
		entry.prefix = prefix
		trial.pendingFast = entry
		return
	}
	if !needsFinal {
		cache.rememberPrepared(entry)
	}
}

// finishManufacturing 职责：按当前运输合同分配已落位工区；使用：原搜索及制造回放共用；边界：当前端口和塔参数总是重新核验。
func finishManufacturing(req *Request, input ProductionRequest, actual *industryplan.PlanetActual, boundary []build.BoundaryPort, directGroups, directItems int) error {
	ports, err := configureManufacturingTowers(input.Plan, len(req.Objects), func(i int) *blueprint.Building {
		return &req.Objects[i].Building
	}, boundary, req.addFleetFeed, actual.Ports...)
	if err != nil {
		return err
	}
	if input.Options.PlanetaryReceivers {
		req.manufacturingReceivers = slices.Clone(boundary)
	}
	req.localPorts = append(req.localPorts, boundary...)
	for _, port := range ports {
		addActualPort(actual, port)
	}
	if directGroups > 0 {
		actual.Warnings = append(actual.Warnings, fmt.Sprintf("本星有 %d 组制造工序用传送带直接衔接，共输送 %d 种中间品。物流运输机需求按实际塔槽统计。", directGroups, directItems))
	}
	return nil
}

// manufacturingSettings 区分常规报价和紧凑施工的模板、工区落点和前缀缓存。
type manufacturingSettings struct {
	build.Setting
	CompactMachineRows bool `json:",omitempty"`
	AllowStationPair   bool `json:",omitempty"`
}

func (o ProductionOptions) manufacturingSettings() manufacturingSettings {
	return manufacturingSettings{o.Setting, o.CompactMachineRows, o.CompactMachineRows && o.AllowStationPair}
}

// independentOptions 为紧凑复排中的独立小工区沿用常规模板。
// 普通缓存塔的首选跨度已容得下整行时没有第二行可合带。使用同一套参数生成与查找，
// 真实落位、带口和供电照常重验。研究站、组合直连与无法判断的机组维持原搜索。
func (in ProductionRequest) independentOptions(material quant.Result) ProductionOptions {
	o := in.Options
	if !o.CompactMachineRows || !o.Setting.EnableIntermediateBuffer || len(material.Productions) != 1 {
		return o
	}
	p := material.Productions[0]
	if p.MachineType == 6 {
		return o
	}
	d, err := quant.LoadDataset(material.Dataset)
	if err != nil {
		return o
	}
	if rows, _, ok := buildcore.CompactModuleSize(d, p, o.Setting); ok && rows == 1 {
		o.CompactMachineRows = false
		if o.Setting.MaxLays >= buildcore.DefaultLabLayers {
			o.Setting.MaxLays = 0
		}
	}
	return o
}

// independentTemplateIdentity 让按需生成与并行准备使用同一个额定合同、版本及设备设置。
func independentTemplateIdentity(material quant.Result, setting manufacturingSettings, parallel int) (string, error) {
	b, err := json.Marshal(struct {
		Production  quant.Production
		Setting     manufacturingSettings
		Dataset     string
		DataVersion string
		GameVersion string
		Concurrency int
	}{material.Productions[0], setting, material.Dataset, material.DataVersion, material.GameVersion, parallel})
	return string(b), err
}

// prepareIndependentBatch 在连续工区中准备至多三个不同的额定模板。当前块保留实际生成结果，后续块只保留成功，不消耗有限候选预算。
func prepareIndependentBatch(ctx context.Context, cache *sync.Map, input ProductionRequest, parallel int, region build.DensityLatitudeOption, index int, placed []bool, key string, material quant.Result) {
	limit := min(3, runtime.GOMAXPROCS(0)/parallel)
	if limit < 2 {
		return
	}
	type job struct {
		key     string
		plan    quant.Result
		options ProductionOptions
	}
	jobs := []job{{key, material, input.independentOptions(material)}}
	seen := map[string]bool{key: true}
	rows := input.Plan.Plan.Productions
	for i := index + 1; i < min(len(rows), index+9) && len(jobs) < limit; i++ {
		if placed[i] || ctx.Err() != nil {
			continue
		}
		plan, err := moduleMaterialPlan(ctx, input.Plan.Plan, rows[i], i)
		if err != nil {
			continue
		}
		options := input.independentOptions(plan)
		id, err := independentTemplateIdentity(plan, options.manufacturingSettings(), parallel)
		if err != nil {
			continue
		}
		regular := region.Value + "/" + id
		fast := "relocate/" + regular
		if seen[fast] {
			continue
		}
		seen[fast] = true
		if _, ok := cache.Load(regular); ok {
			continue
		}
		if _, ok := cache.Load(fast); ok {
			continue
		}
		jobs = append(jobs, job{fast, plan, options})
	}
	if len(jobs) < 2 {
		return
	}
	var workers sync.WaitGroup
	for _, j := range jobs {
		workers.Add(1)
		go func() {
			defer workers.Done()
			cachedIndependentTemplate(ctx, cache, j.key, j.key, j.options, j.plan, parallel, region, false, j.key != key)
		}()
	}
	workers.Wait()
}

// generateIndependentTemplate 职责：为可迁星合同的单块或额外纬区执行限时试摆。使用：独立制造模板初筛。边界：原星后备使用调用方的完整搜索时窗。
func generateIndependentTemplate(ctx context.Context, opts ProductionOptions, plan quant.Result, workers int, region build.DensityLatitudeOption, timedTrial bool) (moduleTemplate, error) {
	if timedTrial {
		parent := ctx
		var cancel context.CancelFunc
		ctx, cancel = search.WithActiveTimeout(ctx, initialTemplateWindow)
		defer cancel()
		template, err := generateManufacturingTemplate(ctx, opts, plan, workers, region, false)
		if status := ctx.Err(); status != nil {
			// 有效时窗在暂停控制下以取消实现，只有自己的时窗耗尽才能在限时键上复用。
			issue := &blueprint.Error{Code: "GEN_E_CANCELED", Message: "蓝图生成已取消"}
			if errors.Is(status, context.DeadlineExceeded) || errors.Is(context.Cause(ctx), context.DeadlineExceeded) {
				issue = &blueprint.Error{Code: "GEN_E_TIMEOUT", Message: "独立制造模板有效时窗已耗尽"}
				if parent.Err() == nil {
					status = context.DeadlineExceeded
				}
			}
			return moduleTemplate{}, fmt.Errorf("%w: %w", issue, status)
		}
		return template, err
	}
	return generateManufacturingTemplate(ctx, opts, plan, workers, region, false)
}

const initialTemplateWindow = 12 * time.Second

// generateManufacturingTemplate 复用原版塔模式的路由与严格编解码，缓存只保存落位所需的数据。
func generateManufacturingTemplate(ctx context.Context, options ProductionOptions, material quant.Result, parallel int, region build.DensityLatitudeOption, keepAlternative bool) (moduleTemplate, error) {
	request := build.Request{Plan: material, Mode: 4, Setting: options.Setting, Name: options.Name, CandidateConcurrency: parallel, FirstVerifiedLayout: options.firstVerifiedLayout, SettleVerifiedLayout: options.settleVerifiedLayout,
		CompactMachineRows: options.CompactMachineRows,
		AllowStationPair:   options.CompactMachineRows && options.AllowStationPair,
		SurfaceLayout:      &build.SurfaceLayout{Mode: "explicitTropic", GridSegment: 200, LatitudeZone: region.Value, ExpandAdjacent: true}}
	if !keepAlternative {
		return decodedModuleTemplate(build.Generate(ctx, request))
	}
	generated, verified, err := build.GenerateWithStationAlternative(ctx, request)
	template, err := decodedModuleTemplate(generated, err)
	if err == nil && verified != nil {
		var once sync.Once
		var other moduleTemplate
		template.alternative = func(ctx context.Context) moduleTemplate {
			once.Do(func() {
				var err error
				other, err = decodedModuleTemplate(buildcore.Encode(ctx, *verified))
				verified = nil
				if err != nil || !other.hasDirectRoutes(material.FlowGraph) {
					other = moduleTemplate{}
				}
			})
			return other
		}
	}
	return template, err
}

func decodedModuleTemplate(generated build.Result, err error) (moduleTemplate, error) {
	if err != nil {
		return moduleTemplate{}, err
	}
	document, err := decodeModulePlacement(generated.Blueprint)
	if err != nil {
		return moduleTemplate{}, err
	}
	return moduleTemplate{generated: build.Result{SurfacePlan: generated.SurfacePlan, LogisticsSummary: generated.LogisticsSummary}, document: document}, nil
}

// reserveManufacturing 职责：在必然扩容时，按已实摆的每台设备实体量估算下一段空间。
// 使用：只为已经选定的制造块预留追加容量。边界：最多多留一个已建制造前缀，不改变可见实体和编号。
func reserveManufacturing(objects []Object, initial, count, machines, total int) []Object {
	if count <= cap(objects)-len(objects) || machines <= 0 || total <= machines {
		return objects
	}
	need := len(objects) + count
	placed := need - initial
	remaining := min(machines, total-machines)
	extra := int(float64(placed) * float64(remaining) / float64(machines))
	if extra <= need/3 || extra > math.MaxInt-need {
		return objects
	}
	grown := make([]Object, len(objects), need+extra)
	copy(grown, objects)
	return grown
}

// attachManufacturing 在整个模块通过落位后提交真实建筑、引用和边界，用同一偏移保留内部传送带链。
func attachManufacturing(req *Request, objects []Object, ports []build.BoundaryPort, version string, occupied *obstacleIndex, catalog *placement.Catalog, boundary *[]build.BoundaryPort) {
	start := nextObjectIndex(req.Objects)
	for i := range objects {
		b := &objects[i].Building
		b.Index += start
		if b.InputObjIdx >= 0 {
			b.InputObjIdx += start
		}
		if b.OutputObjIdx >= 0 {
			b.OutputObjIdx += start
		}
	}
	req.Objects = append(req.Objects, objects...)
	occupied.addElevatedBeltObstacles(objects, catalog)
	occupied.addManufacturing(objects, catalog)
	for _, port := range ports {
		port.BuildingIndex += int(start)
		*boundary = append(*boundary, port)
	}
	if req.GameVersion == "" {
		req.GameVersion = version
	}
}

// placeManufacturingTemplate 职责：在模板许可纬行内搜索真实落点；使用：制造模块装配；边界：平移后的球面线路须重新通过完整几何与编码自检，模板本身只读。
func placeManufacturingTemplate(ctx context.Context, req Request, document blueprint.Document, anchor int, region build.DensityLatitudeOption, module string, cursor *moduleSiteCursor, occupied obstacleIndex, catalog *placement.Catalog) ([]Object, error) {
	cursor.shiftedPole = false
	avoidBelt := req.avoidFinalBelt.avoidAt(req, module)
	repeats := func(objects []Object) bool {
		return repeatsStoragePolePlacement(req.avoidFinalPole, module, objects) || avoidBelt != nil && avoidBelt(objects)
	}
	if cursor.certified {
		cursor.certified = false
		if err := search.Checkpoint(ctx); err != nil {
			return nil, err
		}
		objects, err := ProjectDocument(ctx, document, cursor.placedAt, module)
		if err == nil && !cursor.outOfOrder {
			cursor.x += moduleLongitudeStride
		}
		if err != nil || !repeats(objects) {
			return objects, err
		}
	}
	latitudeStep, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	local := req
	local.Foundation = ""
	local.placementIndices = nil
	completePlacement := occupied.manufacturingPrefix
	if completePlacement {
		for _, building := range document.Buildings {
			// 这些设施还依赖专用动态判据，不可借用普通制造模块预检。
			if building.ItemID == 2213 || building.ItemID == 2306 {
				completePlacement = false
				break
			}
		}
	}
	var beltConflict buildcore.PlanetBeltConflict
	probeCtx := buildcore.WithPlanetBeltConflict(ctx, &beltConflict)
	placementConflict := buildcore.PlanetPlacementConflict{
		AfterStatic: req.projectedPoleRepair && slices.ContainsFunc(document.Buildings, storagePoleObstacle),
	}
	probeCtx = buildcore.WithPlanetPlacementConflict(probeCtx, &placementConflict)
	verifyProjected := func(checkCtx context.Context, objects []Object, position Position, checked bool) ([]Object, error) {
		beltConflict.Rechecked = false
		placementConflict.Rechecked = false
		if !checked && local.placementIndices == nil {
			local.Obstacles = extendOccupancy(req, catalog)
			indices, err := indexPlacement(local)
			if err != nil {
				return nil, err
			}
			local.placementIndices = indices
		}
		local.Objects = objects
		if !req.projectedPoleRepair {
			return objects, cursor.offAnchor.verifyAfterPlacement(checkCtx, local, document, position, checked)
		}
		var conflict buildcore.PlanetStaticConflict
		err := cursor.offAnchor.verifyAfterPlacement(buildcore.WithPlanetStaticConflict(checkCtx, &conflict), local, document, position, checked)
		if err != nil && conflict.Found {
			if repaired := repairProjectedStoragePole(ctx, req, local, conflict, occupied, catalog, checked); repaired != nil {
				cursor.shiftedPole = true
				return repaired, nil
			}
		}
		return objects, err
	}
	if p := cursor.preferred; p != nil {
		cursor.preferred = nil
		if err := search.Checkpoint(ctx); err != nil {
			return nil, err
		}
		objects, err := ProjectDocument(ctx, document, *p, module)
		if err == nil && !repeats(objects) && !req.siteOccupied(ctx, objects, occupied, catalog) && !req.terrainConflict(objects, catalog) {
			if p.Latitude != float64(float32(anchor)*float32(latitudeStep)) {
				objects, err = verifyProjected(probeCtx, objects, *p, completePlacement && req.nativePadsAfterTerrain(objects))
			}
			if err == nil {
				cursor.placedAt, cursor.outOfOrder = *p, true
				return objects, nil
			}
		}
	}
	rows := moduleLatitudeRows(document, anchor, region, catalog)
	// 先查实际物流塔及分散在布局中的真实建筑。其任一冲突都能淘汰此位置，通过后仍逐栋复核。
	probe := document
	probe.Buildings = nil
	if len(document.Buildings) > 64 {
		for _, b := range document.Buildings {
			if b.ItemID == 2104 {
				probe.Buildings = append(probe.Buildings, b)
			}
		}
		for i := 0; i < len(document.Buildings); i += (len(document.Buildings) + 23) / 24 {
			if b := document.Buildings[i]; b.ItemID != 2104 {
				probe.Buildings = append(probe.Buildings, b)
			}
		}
		// 抽查只读占地与连接。正式落位的建筑仍单独持有其完整塔槽和设备参数。
		for i := range probe.Buildings {
			probe.Buildings[i].Parameters = nil
		}
	}
	// 本次试摆中，抽样和完整模板各自沿用原顺序的静态半径。地形、敌盒与端点始终按当前姿态复核。
	var samplePlacement, fullPlacement templatePlacementRadii
	var recheckedAt Position
	for ; cursor.row < len(rows); cursor.row, cursor.x = cursor.row+1, 0 {
		row := rows[cursor.row]
		latitude := float64(float32(row) * float32(latitudeStep))
		step, err := geometry.PasteLongitudeStep32(geometry.Radians(latitude), geometry.Vanilla200)
		if err != nil {
			return nil, err
		}
		width := int(math.Round(2 * math.Pi / float64(step)))
		var sample, previous []Object
		// 只在该格已判定后推进；投影或校验中途超时时，直连重核仍从这个格开始。
		for ; cursor.x < width; cursor.x += moduleLongitudeStride {
			if err := search.Checkpoint(ctx); err != nil {
				return nil, err
			}
			x := cursor.x
			position := Position{Latitude: latitude, Longitude: float64(x) * float64(step)}
			if len(probe.Buildings) > 0 {
				if samplePlacement.stillBlocked(probe, position, step, sample, occupied, catalog) {
					continue
				}
				sample, err = projectModuleAtLongitude(ctx, probe, position, step, module, sample)
				if err == nil && (samplePlacement.conflicts(sample, occupied, catalog) || req.terrainConflict(sample, catalog)) {
					continue
				}
			}
			if fullPlacement.stillBlocked(document, position, step, previous, occupied, catalog) {
				continue
			}
			objects, err := projectModuleAtLongitude(ctx, document, position, step, module, previous)
			if err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				cursor.last, cursor.recheckAt = err, nil
				break
			}
			previous = objects
			if fullPlacement.conflicts(objects, occupied, catalog) || repeats(objects) ||
				req.siteOccupiedAfterPlacement(ctx, objects, occupied, catalog) || req.terrainConflict(objects, catalog) {
				continue
			}
			if row != anchor {
				// Build 复核球面几何，内部 Encode 已严格解码并逐字节比对，无需重复解码。
				var err error
				if objects, err = verifyProjected(probeCtx, objects, position, completePlacement && req.nativePadsAfterTerrain(objects)); err != nil {
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					var invalid *Error
					if errors.As(err, &invalid) && invalid.Code == "PLANET_OBSTACLE" {
						return nil, err
					}
					cursor.last, cursor.recheckAt = err, nil
					if beltConflict.Rechecked || placementConflict.Rechecked {
						recheckedAt = position
						cursor.recheckAt = &recheckedAt
					}
					continue
				}
			}
			if err := search.Checkpoint(ctx); err != nil {
				return nil, err
			}
			cursor.x += moduleLongitudeStride
			cursor.placedAt = position
			return objects, nil
		}
	}
	cursor.exhausted = true
	if at := cursor.recheckAt; at != nil {
		// 多个规则可同时拒绝同一落点。整块退回时复走原检查次序，把原先的第一项原因交给分工修复。
		objects, err := ProjectDocument(ctx, document, *at, module)
		if err == nil {
			// 续扫时此前落点可能已有新占地，只还原诊断，不从历史退件直接签发成功。
			current := at == &recheckedAt
			checked := current && completePlacement && (req.Foundation == "" || req.Foundation == "none" || !local.terrainConflict(objects, catalog))
			objects, err = verifyProjected(ctx, objects, *at, checked)
			if err == nil && current {
				cursor.placedAt, cursor.outOfOrder, cursor.exhausted = *at, true, false
				cursor.last, cursor.recheckAt = nil, nil
				return objects, nil
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			cursor.last = err
		}
		cursor.recheckAt = nil
	}
	return nil, cursor.last
}

// stillBlocked 先投影上一经度实测碰撞的那栋建筑。只在同纬行的单 Area 模板上使用；
// 若已离开障碍，整张模板照常投影并核对全部实体、带路及地形。
func (cache *templatePlacementRadii) stillBlocked(document blueprint.Document, pos Position, step geometry.Radians, row []Object, occupied obstacleIndex, catalog *placement.Catalog) bool {
	if !cache.scanned || cache.blockedIndex < 0 || len(document.Areas) != 1 || len(row) != len(document.Buildings) {
		return false
	}
	i := cache.blockedIndex
	obj := row[i]
	source := &document.Buildings[i]
	obj.First.Longitude = float64(float32(pos.Longitude) + source.LocalOffset.X*float32(step))
	obj.Second.Longitude = float64(float32(pos.Longitude) + source.LocalOffset2.X*float32(step))
	return occupiedObject(&obj, groundRadius(catalog, obj.Building), occupied, nil)
}

// projectModuleAtLongitude 按原版单精度次序在当前纬行重算两端经度，多 Area 按各自父链重新投影。
func projectModuleAtLongitude(ctx context.Context, document blueprint.Document, position Position, step geometry.Radians, module string, row []Object) ([]Object, error) {
	if row == nil || len(document.Areas) != 1 {
		return ProjectDocument(ctx, document, position, module)
	}
	longitude := float32(position.Longitude)
	for i := range document.Buildings {
		b := &document.Buildings[i]
		row[i].First.Longitude = float64(longitude + b.LocalOffset.X*float32(step))
		row[i].Second.Longitude = float64(longitude + b.LocalOffset2.X*float32(step))
	}
	return row, nil
}

// moduleLatitudeRows 职责：补足同原生纬带内的整数平移；使用：原锚点优先，其余按距离搜索；边界：仅单 Area，全部双端点及真实水平占地包络不得越过该区域或经度段数变化边界。
func moduleLatitudeRows(document blueprint.Document, anchor int, region build.DensityLatitudeOption, catalog *placement.Catalog) []int {
	rows := []int{anchor}
	if len(document.Areas) != 1 {
		return rows
	}
	segments := int(document.Areas[0].AreaSegments)
	if actual, err := geometry.LongitudeSegmentsAtGrid(anchor, geometry.Vanilla200); err != nil || actual != segments {
		return rows
	}
	low, high := anchor, anchor
	for low > -249 {
		if n, _ := geometry.LongitudeSegmentsAtGrid(low-1, geometry.Vanilla200); n != segments {
			break
		}
		low--
	}
	for high < 249 {
		if n, _ := geometry.LongitudeSegmentsAtGrid(high+1, geometry.Vanilla200); n != segments {
			break
		}
		high++
	}
	latitudeStep, _ := geometry.LatitudeStep32(geometry.Vanilla200)
	minY, maxY := math.Inf(1), math.Inf(-1)
	for _, building := range document.Buildings {
		margin := math.Asin(groundRadius(catalog, building)/200) / float64(latitudeStep)
		for _, point := range []blueprint.Point{building.LocalOffset, building.LocalOffset2} {
			minY = min(minY, float64(point.Y)-margin)
			maxY = max(maxY, float64(point.Y)+margin)
		}
	}
	lo := max(float64(low), region.LatitudeLow*math.Pi/180/float64(latitudeStep))
	hi := min(float64(high), region.LatitudeHigh*math.Pi/180/float64(latitudeStep))
	first, last := int(math.Ceil(lo-minY)), int(math.Floor(hi-maxY))
	for row := first; row <= last; row++ {
		if row == anchor {
			continue
		}
		if n, _ := geometry.LongitudeSegmentsAtGrid(row, geometry.Vanilla200); n == segments {
			rows = append(rows, row)
		}
	}
	extra := rows[1:]
	sort.SliceStable(extra, func(i, j int) bool { return math.Abs(float64(extra[i]-anchor)) < math.Abs(float64(extra[j]-anchor)) })
	return rows
}
