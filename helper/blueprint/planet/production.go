package planet

// 文件职责：将制造、采集及货运计划装配至存档星球；使用：全局规划的逐星终检；边界：只有证据支持的实际速率才可返回。

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/geometry"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

// ProductionOptions 职责：携带生成策略；使用：Generate；边界：仅影响当前星球蓝图。
type ProductionOptions struct {
	firstVerifiedLayout      bool        // 多星初筛先采用已通过规则的模板，完整纬区后备继续比较布局。
	settleVerifiedLayout     bool        // 单星独立试摆在首个合规解后限时选优，同纬原图另存。
	retrySmallMineProjection bool        // 仅本星已证实有终版采点变化时按守边重新选址。
	nearMineTowers           bool        // 岸边普通矿区按原带长缺矿时，重试离矿机较近的塔位。
	reverseMineHeading       bool        // 扩采遗漏同堆矿点时，从反向出带比较另一套已核验布局。
	multiBeltMining          bool        // 大矿机最大化模式允许实际接通多个出矿口；预检、基础施工和扩采使用相同的出带策略。
	minePacking              minePacking // 大矿机合同耗尽后，给该矿种优先试同等出带、少占矿点的布局。
	dedicatedRelayItem       int         // 已证实机位超限时，对主负担货物重试专用中继。
	secondRelayItem          int         // 首个专用中继仍使另一货种超限时，保留两种已观测的专用分配。
	// subdivision 记录本次整星装配是否采用过独立小工区，以及原整块后备的进度。
	subdivision *moduleSubdivision
	// DroneCargo/DroneSpeed 使用当前存档的单机载量与速度，供本地矿料配送的飞行用电核验。
	DroneCargo int
	DroneSpeed float64
	// Name/GameVersion/Foundation 职责：指定蓝图信封与铺设；使用：Build；边界：选项不会写入游戏。
	Name, GameVersion, Foundation string
	// Setting 职责：重用工厂生成器选项；使用：生产地块；边界：按原布局规则解释。
	Setting build.Setting
	// Fuel 职责：请求实际发电燃料配套；使用：全局规划与逐星建设；边界：翘曲器补给另由 Setting 控制。
	Fuel bool
	// OrbitalCollectors 职责：标记轨道采集条件；使用：边界诊断；边界：原版不能在气态巨星粘贴。
	OrbitalCollectors bool
	// MaximizeMiningOutput 启用已用固矿矿堆扩采。MiningStationLimit 沿用本单的星球物流塔上限，零表示未设置。
	MaximizeMiningOutput bool
	MiningStationLimit   int
	// RequiredMiningOnly 充分开发的试排只建合同所需矿路，保留多出带和共采能力。额外扩采留给最终工地。
	RequiredMiningOnly bool
	// DevelopResources 非空时，在本星为订单之外的矿种和矿堆建立独立的采集与入塔线路。
	DevelopResources *industryplan.MiningSettings
	// Profile 职责：选择低算力或标准搜索；使用：工厂候选并发与落点探测；边界：全局候选预算由父任务持有。
	Profile string
	// RemoteGroup 职责：携带已核查的原版星际专用分组掩码；使用：实际远程供需塔；边界：零表示由玩家配置配对。
	RemoteGroup uint64
}

// WithCandidateBudget 职责：创建跨星共用的真实求解预算；使用：总任务传回上下文给每次 Generate；边界：进度可读 Used，已有预算不会重置。
func WithCandidateBudget(ctx context.Context, limit int) (context.Context, *buildcore.CandidateBudget) {
	return buildcore.WithCandidateBudget(ctx, limit)
}

// ProductionRequest 职责：绑定逐星计划和存档空间快照；使用：Generate；边界：计划和资源须对应同一星球。
type ProductionRequest struct {
	// Plan 职责：保存制造和边界流；使用：产线及矿区装配；边界：量化方案只读。
	Plan industryplan.PlanetPlan
	// Resources 职责：保存真实矿位及存量；使用：落位和避让；边界：不管存档文件读写。
	Resources saveanalysis.PlanetResourceDetail
	// Options 职责：保存当次蓝图配置；使用：局部与整体生成；边界：不更改设置持久化。
	Options ProductionOptions
}

// ProductionResult 职责：交付整星蓝图和已验证边界能力；使用：全局规划复核；边界：缺少任何计划条件时顶层返回错误。
type ProductionResult struct {
	miningWitness     *MiningWitness
	terminalPoleShift bool
	// RequiredGridMW 是实际设备没有新建发电覆盖的持续用电，单独列入本星外接电网。
	RequiredGridMW float64
	// Result 职责：附带整星原版蓝图和锚点；使用：最终导出；边界：不拆成模块发布。
	Result
	// Actual 职责：返回可追溯的边界能力；使用：逐星流量守恒；边界：不复制未连接的计划端口。
	Actual industryplan.PlanetActual
	// Mining 职责：记录真实已放置矿机的覆盖矿点和额定流量；使用：施工清单；边界：包含接驳带实际瓶颈。
	Mining []MiningCoverage
}

type templatePerformanceKey struct{}

// WithTemplatePerformance 按真实星球标识汇报各制造模板的用时；不同星可同时回调。
func WithTemplatePerformance(ctx context.Context, receive func(int64, build.GenerationPerformance)) context.Context {
	return context.WithValue(ctx, templatePerformanceKey{}, receive)
}

// Generate 职责：搜索存档上的落位并装配完整蓝图；使用：逐星规划回调；边界：资料、几何或物流缺口返回带物品的诊断。
func Generate(ctx context.Context, input ProductionRequest) (ProductionResult, error) {
	if control, _ := ctx.Value(miningWitnessContextKey{}).(miningWitnessControl); control.prior != nil {
		used := false
		result, err := generateProduction(context.WithValue(ctx, miningWitnessUsedKey{}, &used), input)
		if err == nil || !used || ctx.Err() != nil || input.Plan.SinglePlanet && industryplan.IsDeferredLayoutPower(err) {
			return result, err
		}
		// 回放影响后续制造或电网占位时，重新尝试原先不受凭证限制的全量搜索。
		return generateProduction(WithMiningWitness(ctx, nil), input)
	}
	return generateProduction(ctx, input)
}

// generateProduction 按既有施工流程生成一颗星球；可选凭证只改变矿区试排入口。
func generateProduction(ctx context.Context, input ProductionRequest) (ProductionResult, error) {
	if receive, _ := ctx.Value(templatePerformanceKey{}).(func(int64, build.GenerationPerformance)); receive != nil {
		ctx = build.WithPerformance(ctx, func(p build.GenerationPerformance) { receive(input.Plan.PlanetID, p) })
	}
	if input.Options.DevelopResources != nil {
		// 优先为矿点固定的工区留地。制造或供电受阻时，先保住原订单，再从剩余位置接矿。
		if len(input.Plan.Plan.Productions) > 0 {
			first := clusterMining{limit: math.MaxInt, beforeFactory: true}
			result, err := generateWithLayoutRetries(ctx, input, &first)
			if err == nil || ctx.Err() != nil || first.placed == 0 {
				return result, err
			}
		}
		return verifiedClusterMining(ctx, input)
	}
	if input.Options.MaximizeMiningOutput && hasSolidMine(input.Plan.Mines) {
		if input.Options.RequiredMiningOnly {
			result, err := generateWithLayoutRetries(ctx, input, &clusterMining{})
			if err == nil || ctx.Err() != nil || industryplan.IsDeferredLayoutPower(err) {
				return result, err
			}
			return generateWithLayoutRetries(ctx, input, nil)
		}
		return generateWithClusterMining(ctx, input)
	}
	return generateWithLayoutRetries(ctx, input, nil)
}

// generateWithLayoutRetries 对每档扩采数量独立执行制造布局和回放后备，避免沿用上一档的试排状态。
func generateWithLayoutRetries(ctx context.Context, input ProductionRequest, expansion *clusterMining) (ProductionResult, error) {
	trial := &moduleSubdivision{retryFastSite: input.Plan.RetryFactoryTemplates}
	input.Options.subdivision = trial
	run := func() (ProductionResult, error) {
		result, err := generate(ctx, input, nil, expansion)
		var failure *Error
		if ctx.Err() == nil && !input.Options.retrySmallMineProjection && errors.As(err, &failure) && failure.Code == "PLANET_MINING_PROJECTION" {
			// 只重跑已证实投影改变覆盖的这颗星，守边重试不沿用原矿路凭证或制造回放游标。
			input.Options.retrySmallMineProjection = true
			ctx = WithMiningWitness(ctx, nil)
			trial.placed, trial.replayed = 0, manufacturingPlacementKey{}
			trial.usedFastSite, trial.usedGroupReplay, trial.used = false, false, false
			return generate(ctx, input, nil, expansion)
		}
		return result, err
	}
	result, err := run()
	if err != nil && (trial.usedFastSite || trial.usedGroupReplay || trial.used) {
		// 已实测并接通的制造布局可以先试补机组。分工层保留未缩区、未回放的原合同后备。
		if deferred := industryplan.DeferFastLayoutPower(ctx, err); deferred != nil {
			return result, deferred
		}
	}
	if err != nil && ctx.Err() == nil && trial.usedFastSite {
		if trial.replayed.planetID != 0 && shouldRetryManufacturingPlacement(err) {
			jobs, _ := ctx.Value(templateJobsKey{}).(*templateJobs)
			jobs.placements.forget(trial.replayed)
			jobs.placementFallbacks.Add(1)
		}
		var placement *industryplan.FactoryPlacementError
		if input.Plan.DeferFactoryFallback && errors.As(err, &placement) && placement.MinimumPowerMW == 0 &&
			factoryTailCut(input.Plan, placement.FirstUnplaced) {
			feedback := *placement
			feedback.DeferredTemplates = true
			return ProductionResult{}, &feedback
		}
		// 快速首轮的制造站已参与后续塔位、供电和整星校验，失败时从原设施与原组顺序重来。
		trial.retryFastSite, trial.usedFastSite, trial.used, trial.usedGroupReplay, trial.placed = true, false, false, false, 0
		trial.replayed = manufacturingPlacementKey{}
		result, err = run()
	}
	if err != nil && ctx.Err() == nil && trial.usedGroupReplay {
		// 已采用的落点可能影响后续塔位和接电。禁用本次工区回放，按原顺序完整重验。
		trial.retryGroupReplay, trial.usedGroupReplay, trial.placed = true, false, 0
		if jobs, _ := ctx.Value(templateJobsKey{}).(*templateJobs); jobs != nil {
			jobs.placementFallbacks.Add(1)
			jobs.placements.forget(trial.replayed)
		}
		trial.replayed = manufacturingPlacementKey{}
		result, err = run()
	}
	if err != nil && ctx.Err() == nil && trial.replayed.planetID != 0 && shouldRetryManufacturingPlacement(err) {
		jobs, _ := ctx.Value(templateJobsKey{}).(*templateJobs)
		replayed := trial.replayed
		jobs.placements.forget(replayed)
		jobs.placementFallbacks.Add(1)
		trial.replayed, trial.used, trial.placed = manufacturingPlacementKey{}, false, 0
		// 保留模板和逐块落点提示，恢复完整装配以重验后续物流或供电与工区的相互占用。
		result, err = run()
		if err != nil && shouldRetryManufacturingPlacement(err) {
			jobs.placements.forget(replayed)
		}
	}
	if err != nil && trial.used && ctx.Err() == nil {
		// 小工区补救可能多占塔位或用电。后续校验失败时恢复原整块与原选区顺序。
		trial.retryWhole, trial.placed = true, 0
		result, err = run()
	}
	var collision *storagePolePlacementFailure
	if ctx.Err() == nil && errors.As(err, &collision) {
		// 本星其余位置保持原搜索候选；在接端口和复核电网之前，不能继续选已知撞对原落点。
		trial.avoidFinalPole, trial.retryGroupReplay, trial.placed = collision, true, 0
		trial.replayed = manufacturingPlacementKey{}
		if moved, movedErr := run(); movedErr == nil {
			return moved, nil
		} else if ctx.Err() != nil {
			return ProductionResult{}, ctx.Err()
		}
	}
	return result, err
}

type sourceSurveyBatchKey struct{}

// SurveySourceLoad 复用施工入口核验采集、取水和接收器落位，并返回这些设施的实装负荷。仅完整 Generate 能出图。
func SurveySourceLoad(ctx context.Context, input ProductionRequest) (SourceLoad, error) {
	var load SourceLoad
	used, _ := ctx.Value(miningWitnessUsedKey{}).(*bool)
	if used == nil {
		used = new(bool)
	}
	batch := industryplan.BatchSourceSurvey(ctx)
	if batch {
		ctx = context.WithValue(ctx, sourceSurveyBatchKey{}, true)
	}
	_, err := generate(context.WithValue(ctx, miningWitnessUsedKey{}, used), input, &load, nil)
	if err != nil && *used && ctx.Err() == nil {
		load = SourceLoad{}
		_, err = generate(WithMiningWitness(ctx, nil), input, &load, nil)
	}
	if issue := sourceSurveyMaxRetry(ctx, input, err); batch && issue != nil {
		var alternative SourceLoad
		_, retry := generate(WithMiningWitness(ctx, nil), input, &alternative, &clusterMining{})
		if ctx.Err() != nil {
			return SourceLoad{}, ctx.Err()
		}
		if retry == nil {
			return alternative, nil
		}
		var next *Error
		if errors.As(retry, &next) && next.Code == "PLANET_MINING_SITE" &&
			(next.mineIndex > issue.mineIndex || next.mineIndex == issue.mineIndex &&
				next.AvailableRatePerMinute > issue.AvailableRatePerMinute) {
			issue = next
		}
		failure := *issue
		// 两条路径的失败只核对此完整合同，不能用单条回执覆盖其它需求量。
		failure.miningRange = nil
		err = &failure
	}
	return load, err
}

// sourceSurveyMaxRetry 检查普通路径早停的前序固矿是否可能换址；在第一个失败矿种内不能提前满足需求。
func sourceSurveyMaxRetry(ctx context.Context, input ProductionRequest, err error) *Error {
	var issue *Error
	if ctx.Err() != nil || !input.Options.MaximizeMiningOutput ||
		!errors.As(err, &issue) || issue.Code != "PLANET_MINING_SITE" || issue.mineIndex <= 0 ||
		issue.mineIndex >= len(input.Plan.Mines) {
		return nil
	}
	if slices.ContainsFunc(input.Plan.Mines[:issue.mineIndex], func(mine industryplan.Mine) bool { return mine.FacilityID == 2316 }) {
		return issue
	}
	return nil
}

// CheckSourceSites 检查同一采集和接收器合同的落位，供只需几何结果的回放程序使用。供电下限由 SurveySourceLoad 的调用方另算。
func CheckSourceSites(ctx context.Context, input ProductionRequest) error {
	_, err := SurveySourceLoad(ctx, input)
	return err
}

// generate 按合同顺序装配同一批实体。分工预检在采集段完成时退出，制造、物流和供电由完整施工核验。
func generate(ctx context.Context, input ProductionRequest, sourceLoad *SourceLoad, expansion *clusterMining) (result ProductionResult, resultErr error) {
	if trial := input.Options.subdivision; trial != nil {
		defer func() {
			if entry := trial.pendingFast; entry != nil {
				jobs, _ := ctx.Value(templateJobsKey{}).(*templateJobs)
				jobs.placements.finishFast(entry, resultCanPublishManufacturing(ctx, result, resultErr))
				trial.pendingFast = nil
			}
		}()
	}
	if expansion != nil {
		// 同一扩采数量遇到工区重排时从空图重新登记，以本轮实接数核对塔数、供电和下一次回退。
		expansion.placed = 0
	}
	stage := industryplan.NewLayoutStageTimer(ctx)
	stage("地形与已有建筑")
	defer stage("")
	plan, options := input.Plan, input.Options
	catalog, err := placement.LoadCatalog()
	if err != nil {
		return ProductionResult{}, err
	}
	request, err := savedConstructionRequest(input, catalog)
	if err != nil {
		return ProductionResult{}, err
	}
	stage("矿区与液体采集")
	input.Options.multiBeltMining = options.MaximizeMiningOutput
	input.Options.MaximizeMiningOutput = expansion != nil && options.MaximizeMiningOutput
	input.Options.reverseMineHeading = expansion != nil && expansion.reverse
	actual, mining, err := placeMining(ctx, &request, input, catalog)
	if err != nil {
		return ProductionResult{}, err
	}
	request.mineCoverage = mining
	stage("光子接收")
	if err := appendPhotons(ctx, &request, input, &actual, catalog); err != nil {
		return ProductionResult{}, err
	}
	if sourceLoad != nil {
		*sourceLoad = measuredSourceLoad(request)
		return ProductionResult{}, ctx.Err()
	}
	if plan.CanRelocate && !plan.SinglePlanet ||
		plan.SinglePlanet && (options.Setting.NeedPower == nil || *options.Setting.NeedPower) {
		if err := measuredSourceLoad(request).CheckManufacturingPower(plan, options.Setting.InserterLv); err != nil {
			return ProductionResult{}, err
		}
	}
	baseMines := len(mining)
	if expansion != nil && expansion.beforeFactory {
		stage("全星资源采集")
		mining, err = expansion.appendMiners(ctx, &request, input, mining, catalog)
		if err != nil {
			return ProductionResult{}, err
		}
		request.mineCoverage = mining
		// 新矿路已经占满供电余量时，直接回到保主单路径，避免完整试排一个必定超载的工厂。
		if expansion.placed > 0 && plan.Power != nil {
			if floor := measuredSourceLoad(request).shortfall(plan, options.Setting.InserterLv); floor > 0 {
				return ProductionResult{}, &industryplan.PowerLoadError{RequiredMW: floor, Err: fmt.Errorf("新增采集后供电不足")}
			}
		}
	}
	stage("制造模板与传送带落位")
	if err := appendManufacturing(ctx, &request, input, &actual, catalog); err != nil {
		return ProductionResult{}, err
	}
	stage("收发站与配船")
	if err := appendReceiving(ctx, &request, input, &actual, catalog); err != nil {
		return ProductionResult{}, err
	}
	if expansion != nil && expansion.limit > 0 && !expansion.beforeFactory {
		if options.DevelopResources != nil {
			stage("全星资源采集")
		} else {
			stage("固体矿堆扩采")
		}
		mining, err = expansion.appendMiners(ctx, &request, input, mining, catalog)
		if err != nil {
			return ProductionResult{}, err
		}
		request.mineCoverage = mining
		if expansion.reverseDominated(mining, input.Options.subdivision) {
			// 反向试排到此已确定不能替换原图；空蓝图只在内部表示未获选，不能作为施工缓存或交付。
			return ProductionResult{Mining: mining}, nil
		}
	}
	if slices.ContainsFunc(mining, func(row MiningCoverage) bool { return row.FacilityID == 2301 }) {
		points := miningVeinPoints(&request, input)
		request.smallMineProjection = &smallMineProjection{points, indexVeinNeighborhoods(points, minerScanRadius)}
	}
	if expansion != nil && expansion.trimPower && expansion.placed > 0 && plan.Power != nil {
		return finishClusterPower(ctx, input, request, actual, mining, baseMines, catalog, stage)
	}
	return finishProduction(ctx, input, request, actual, mining, len(mining)-baseMines, catalog, stage)
}

// finishProduction 职责：按实际落位装配供电、校验端口并编码；使用：必需工区与可选扩采已落位；边界：只有完整通过才交付。
func finishProduction(ctx context.Context, input ProductionRequest, request Request, actual industryplan.PlanetActual, mining []MiningCoverage, optionalMines int, catalog *placement.Catalog, stage func(string)) (ProductionResult, error) {
	plan, options := input.Plan, input.Options
	fail := func(item int, code, message string) (ProductionResult, error) {
		return ProductionResult{}, &Error{PlanetID: plan.PlanetID, Item: item, Code: code, Message: message}
	}
	stage("供电、燃料与电网")
	if err := appendEnergy(ctx, &request, input, &actual, catalog); err != nil {
		return ProductionResult{}, err
	}
	stage("实物复核与蓝图编码")
	if err := configureFleetCharging(&request, plan, &actual); err != nil {
		return ProductionResult{}, err
	}
	for _, desired := range plan.Ports {
		found := false
		for _, port := range actual.Ports {
			if port.Kind == desired.Kind && port.ItemID == desired.ItemID && port.PeerPlanetID == desired.PeerPlanetID && port.RatePerMinute+1e-6 >= desired.RatePerMinute && port.StorageItems >= desired.StorageItems {
				found = true
				break
			}
		}
		if !found {
			return fail(desired.ItemID, "PLANET_PORT", fmt.Sprintf("本星 %s 端口缺少可验证带路或库存，目标 %.3f 件/分钟、%d 件", desired.Kind, desired.RatePerMinute, desired.StorageItems))
		}
	}
	for i := range request.Objects {
		building := &request.Objects[i].Building
		configureRemoteGroup(building, options.RemoteGroup)
		DisableVesselAutoReplenishment(building)
		if building.ItemID == 2104 && len(building.Parameters) > 324 && plan.WarpDistance > 0 {
			building.Parameters[324] = int32(math.Round(plan.WarpDistance))
		}
		if building.ItemID == 2104 && len(building.Parameters) == 2048 && len(plan.OutboundFleet) > 0 {
			for slot := 0; slot < 5; slot++ {
				if building.Parameters[slot*6] > 0 && building.Parameters[slot*6+2] == 1 {
					// 飞船往返持续耗电按满舱折算，仅远供发船塔采用此起运设置。
					building.Parameters[327] = 100
					break
				}
			}
		}
	}
	output, request, err := buildProductionGeometry(ctx, request, plan, catalog)
	if err != nil {
		return ProductionResult{}, err
	}
	if options.MiningStationLimit > 0 && output.StationCount > options.MiningStationLimit && optionalMines > 0 {
		return fail(0, "PLANET_MINING_STATIONS", "扩采矿机接驳后超过本星物流塔数量上限")
	}
	return ProductionResult{Result: output, Actual: actual, Mining: mining, RequiredGridMW: request.requiredGridMW, terminalPoleShift: request.finalPoleShift,
		miningWitness: captureMiningWitness(ctx, input, request, mining)}, nil
}

// resultCanPublishManufacturing 保证最终蓝图确是已验的同一份制造几何。末端移动过电杆时，不能把暂存的旧位置认证通过。
func resultCanPublishManufacturing(ctx context.Context, result ProductionResult, err error) bool {
	return err == nil && ctx.Err() == nil && result.Blueprint != "" && !result.terminalPoleShift
}

// productionMaterialPlan 职责：将边界间直通流从制造黑盒切出；使用：独立物流、采集和供电设施另行承担这些流量；边界：保留生产配方消耗、制造和联产的全部物料，不修改整星计划。
func productionMaterialPlan(ctx context.Context, site industryplan.PlanetPlan) (quant.Result, error) {
	plan := site.Plan
	graph := plan.FlowGraph
	if graph == nil {
		rebuilt, err := quant.BuildFlowGraphContext(ctx, plan)
		if err != nil {
			return quant.Result{}, err
		}
		graph = &rebuilt
	}
	kinds := make(map[string]string, len(graph.Nodes))
	for _, node := range graph.Nodes {
		kinds[node.ID] = node.Kind
	}
	inputs, targets, leftovers := map[int]float64{}, map[int]float64{}, map[int]float64{}
	for _, edge := range graph.Edges {
		source := kinds[edge.SourceNodeID]
		if source != "raw-source" && source != "external-source" {
			continue
		}
		switch kinds[edge.TargetNodeID] {
		case "target-sink":
			targets[edge.ItemID] += edge.RatePerMinute
		case "leftover-sink":
			leftovers[edge.ItemID] += edge.RatePerMinute
		default:
			continue
		}
		inputs[edge.ItemID] += edge.RatePerMinute
	}
	if len(inputs) == 0 {
		return plan, nil
	}
	// 按已配对直通边同步扣减两端，重复物品条目逐项消费；制造支路和原始切片均保留。
	trimRates := func(rates []quant.ItemRate, remaining map[int]float64) []quant.ItemRate {
		var kept []quant.ItemRate
		for _, rate := range rates {
			delta := min(rate.RatePerMinute, remaining[rate.ItemID])
			rate.RatePerMinute -= delta
			remaining[rate.ItemID] -= delta
			if rate.RatePerMinute > 0 {
				kept = append(kept, rate)
			}
		}
		return kept
	}
	plan.RawInputs = trimRates(site.Plan.RawInputs, inputs)
	plan.Leftovers = trimRates(site.Plan.Leftovers, leftovers)
	remainingInputs := map[int]bool{}
	for _, raw := range plan.RawInputs {
		remainingInputs[raw.ItemID] = true
	}
	plan.ExternalInputItemIDs = nil
	for _, item := range site.Plan.ExternalInputItemIDs {
		if remainingInputs[item] {
			plan.ExternalInputItemIDs = append(plan.ExternalInputItemIDs, item)
		}
	}
	plan.Targets = nil
	for _, target := range site.Plan.Targets {
		delta := min(target.RatePerMinute, targets[target.ItemID])
		target.RatePerMinute -= delta
		targets[target.ItemID] -= delta
		if target.RatePerMinute > 0 {
			plan.Targets = append(plan.Targets, target)
		}
	}
	projected, err := quant.BuildFlowGraphContext(ctx, plan)
	if err != nil {
		return quant.Result{}, err
	}
	plan.FlowGraph = &projected
	plan.PlanID += "-factory-" + projected.Digest
	return plan, nil
}

// protectVein 登记矿点的地基保护格及设备避让范围，供工区选址和整图终检共用。
func (req *Request) protectVein(vein saveanalysis.PlanetVein) {
	p, err := savePosition(vein.Position)
	if err != nil {
		return
	}
	req.Protected = append(req.Protected, Cell{Longitude: p.Longitude, Latitude: p.Latitude, buried: vein.IsDeepBuried()})
	lift, radius := veinCollider(vein.VeinType)
	if !vein.IsSurfaceMiningBlocked() {
		addBody := func(position Position) {
			body := Obstacle{Position: position, Radius: radius}
			req.minerals = append(req.minerals, body)
			req.veinBodies.add(body)
		}
		// 原地形上的矿石碰撞球可能伸入高架带；地表投影仍用于保护地面设备的占地。
		p.Height += lift / float64(geometry.LayerPitch)
		addBody(p)
		if vein.VeinType != 7 && (req.Foundation == "construction" || req.Foundation == "planet") {
			p.Height = (lift - reformedVeinDepth) / float64(geometry.LayerPitch)
			addBody(p)
		}
		p.Height = 0
	}
	req.minerals = append(req.minerals, Obstacle{Position: p, Radius: radius})
}

// savePosition 职责：从存档本地向量换算球面位置；使用：建筑和矿位；边界：原版半径。
func savePosition(v galaxy.Vector) (Position, error) {
	point, err := geometry.WorldToSurface(geometry.WorldPoint{Frame: geometry.PlanetWorldFrame(), X: geometry.WorldLength(v.X), Y: geometry.WorldLength(v.Y), Z: geometry.WorldLength(v.Z)})
	return Position{Longitude: float64(point.Longitude), Latitude: float64(point.Latitude), Height: float64(point.Height)}, err
}

// occupancyRadius 职责：提供已知存量安全包围；使用：资源详情缺少模型号时；边界：从同一物品的全部已知模型取最大值。
func occupancyRadius(catalog *placement.Catalog, item int16) float64 {
	radius := 1.5
	for _, model := range catalog.ModelsForItem(item) {
		radius = max(radius, recordRadius(catalog, blueprint.Building{ItemID: item, ModelIndex: model}))
	}
	if item == 2103 || item == 2104 {
		radius = max(radius, 25)
	}
	return radius
}

// placementConflict 职责：快速筛查模块与现有范围；使用：候选落位；边界：最终装配仍复核实际规则。
func placementConflict(objects []Object, index obstacleIndex, catalog *placement.Catalog) bool {
	return placementConflictWithRadii(objects, index, catalog, nil)
}

// templatePlacementRadii 只为同一次试摆中的固定实体序列保留水平半径；第一次试摆仍不分配表。
type templatePlacementRadii struct {
	scanned      bool
	blockedIndex int
	values       []float64
}

func (cache *templatePlacementRadii) conflicts(objects []Object, index obstacleIndex, catalog *placement.Catalog) bool {
	if cache.scanned && cache.values == nil {
		cache.values = make([]float64, len(objects))
	}
	cache.scanned = true
	cache.blockedIndex = firstOccupiedObject(objects, index, catalog, cache.values)
	return cache.blockedIndex >= 0 || index.surfaceRouteConflictWithRadii(objects, catalog, cache.values) >= 0
}

func placementConflictWithRadii(objects []Object, index obstacleIndex, catalog *placement.Catalog, radii []float64) bool {
	return firstOccupiedObject(objects, index, catalog, radii) >= 0 || index.surfaceRouteConflictWithRadii(objects, catalog, radii) >= 0
}

// firstOccupiedObject 返回第一个与现有占用冲突的实体；同一模板平移后可以先核对这个实体的新位置。
func firstOccupiedObject(objects []Object, index obstacleIndex, catalog *placement.Catalog, radii []float64) int {
	var projection geometry.SurfaceProjection32
	for i := range objects {
		obj := &objects[i]
		radius := 0.
		if radii != nil {
			radius = radii[i]
		}
		if radius == 0 {
			radius = groundRadius(catalog, obj.Building)
			if radii != nil {
				radii[i] = radius
			}
		}
		if occupiedObject(obj, radius, index, &projection) {
			return i
		}
	}
	return -1
}

func occupiedObject(obj *Object, radius float64, index obstacleIndex, projection *geometry.SurfaceProjection32) bool {
	for _, p := range []Position{obj.First, obj.Second} {
		point, err := projection.World32(geometry.Radians(p.Longitude), geometry.Radians(p.Latitude), geometry.HeightLayers(p.Height))
		if err != nil || index.conflicts(point, radius) || index.stationConflict(point, obj.Building.ItemID) {
			return true
		}
		if p == obj.First && index.powerNodeConflict(point, obj.Building.ItemID) {
			return true
		}
		if p == obj.Second {
			break
		}
	}
	return false
}
