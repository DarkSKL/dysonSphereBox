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
	// PlanetaryReceivers 只在真实存档已解锁且原计划选定后启用，报价和初次整星求解不尝试换塔。
	PlanetaryReceivers       bool        `json:",omitempty"`
	naturalMinePads          bool        // 最终支脚无地基可托时，重新选用原始地形已能支撑的矿机位。
	firstVerifiedLayout      bool        // 多星初筛先采用已通过规则的模板，完整纬区后备继续比较布局。
	settleVerifiedLayout     bool        // 单星独立试摆在首个合规解后限时选优，同纬原图另存。
	retrySolidMineProjection bool        // 仅本星已证实有终版采点变化时按守边重新选址。
	nearMineTowers           bool        // 岸边普通矿区按原带长缺矿时，重试离矿机较近的塔位。
	reverseMineHeading       bool        // 扩采遗漏同堆矿点时，从反向出带比较另一套已核验布局。
	multiBeltMining          bool        // 大矿机最大化模式允许实际接通多个出矿口；预检、基础施工和扩采使用相同的出带策略。
	scanShore                bool        // 仅矿源预检可并行查询存档的只读岸线；实际落位仍逐格进行。
	minePacking              minePacking // 大矿机合同耗尽后，给该矿种优先试同等出带、少占矿点的布局。
	fixedSurveyOrder         bool        // 矿源预检按同一合同前缀比较缺口。整星施工另有调整矿序的后备。
	dedicatedRelays          []int       // 按实际机位超限先后记录本次配船需隔离的中继，普通试排至多两种。
	// subdivision 记录本次整星装配是否采用过独立小工区，以及原整块后备的进度。
	subdivision *moduleSubdivision
	// DroneCargo/DroneSpeed 使用当前存档的单机载量与速度，供本地矿料配送的飞行用电核验。
	DroneCargo int
	DroneSpeed float64
	// RepairFreightBlocks 仅在固定分工的物流重建中，对完整退件的制造带口另试一次分塔。
	RepairFreightBlocks bool `json:",omitempty"`
	// IsolateInbound 对实测的进料共塔超限另选独立中继，重排后再次完整核验。
	IsolateInbound bool `json:",omitempty"`
	// PreferDirectInbound 在收发混用且直发方案未通过时，保留进料带的远需，改由中继取货发船。
	PreferDirectInbound bool `json:",omitempty"`
	// NearbyFreight 保护直收带口，余量择近转运，只移动新建的同货本地仓。
	NearbyFreight bool `json:",omitempty"`
	// SingleVesselCargo 让一座配船塔只调度一种货物。联合改派可先报价，施工仍按真实共用船队复核。
	SingleVesselCargo bool `json:",omitempty"`
	// ProbeSeparateShipments 仅在有完整原图的可选分货试排启用，各种本地配置独立完整装配一次。
	ProbeSeparateShipments bool `json:",omitempty"`
	// ProbeArrivalLayout 在固定工地拆收发、补收货槽时试排一种布局，未通过时仍须按原合同完整重排。
	ProbeArrivalLayout bool `json:",omitempty"`
	// FreightLayout 只在固定工地的到货快试中使用，工区未匹配时仍先试原布局。
	FreightLayout *FreightLayoutHint `json:",omitempty"`
	// ArrivalRates 按物品列出原实槽接不下的去程批次对应的速率。只用于实物复排，不改整星物料合同。
	ArrivalRates map[int][]float64 `json:",omitempty"`
	// ArrivalWarehouses 在独立交付与生产混合时只增加直通专仓，不向生产中继追加这份来料。
	ArrivalWarehouses map[int]int `json:",omitempty"`
	// ConsolidateIntakes 仅分工冻结后的实装可启用。RelayExports 列出尝试集中派船的货物。
	ConsolidateIntakes bool  `json:",omitempty"`
	RelayExports       []int `json:",omitempty"`
	// SailingRoutes 在整船仓位或预充不足时，用完整航程重签已配船的实物发货塔。
	SailingRoutes []industryplan.Route `json:",omitempty"`
	// Name/GameVersion/Foundation 职责：指定蓝图信封与铺设；使用：Build；边界：选项不会写入游戏。
	Name, GameVersion, Foundation string
	// Setting 职责：重用工厂生成器选项；使用：生产地块；边界：按原布局规则解释。
	Setting build.Setting
	// CompactMachineRows 在获选工地的实物合同上联合规划带速与行宽，不改变初次分工。
	CompactMachineRows bool `json:",omitempty"`
	// AllowStationPair 仅在实档已解锁四向分流器时允许紧凑模板试装共用原料带。
	AllowStationPair bool `json:",omitempty"`
	// ProbeCompactLayout 只对实测机位退件追加一次局部修复，失败时由调用方保留完整原图。
	ProbeCompactLayout bool `json:",omitempty"`
	// CompactFleet 是获选紧凑工区的移位或分块依据。补仓、改派时仍须重验整星。
	CompactFleet *CompactFleetRepair `json:",omitempty"`
	compactProbe *compactFleetProbe  // 仅保存本次可选试排的机位反馈，不写入跨工地缓存。
	// Fuel 职责：请求实际发电燃料配套；使用：全局规划与逐星建设；边界：船用补给由实际派船合同控制。
	Fuel bool
	// OrbitalCollectors 职责：标记轨道采集条件；使用：边界诊断；边界：原版不能在气态巨星粘贴。
	OrbitalCollectors bool
	// MaximizeMiningOutput 启用已用固矿矿堆扩采。MiningStationLimit 沿用本单的星球物流塔上限，零表示未设置。
	MaximizeMiningOutput bool
	MiningStationLimit   int
	// RequiredMiningOnly 让充分开发试排保留最大化选址、多带与共采，仅推迟同堆额外矿机；参与逐星施工缓存键。
	RequiredMiningOnly bool
	// SeparateExportPairs 仅在实物站对无法连通时禁止两货共用发货塔，顺序稳定并参与逐星施工缓存键。
	SeparateExportPairs [][2]int `json:",omitempty"`
	// Profile 职责：选择低算力或标准搜索；使用：工厂候选并发与落点探测；边界：全局候选预算由父任务持有。
	Profile string
	// RemoteGroup 职责：携带已核查的原版星际专用分组掩码；使用：实际远程供需塔；边界：零表示由玩家配置配对。
	RemoteGroup uint64
}

// repairMeasuredBlocks 允许实运试排与固定分工重建共用带口补试。试排仍沿用原来的中继和收发策略。
func (o *ProductionOptions) repairMeasuredBlocks(ctx context.Context) bool {
	return o.RepairFreightBlocks || industryplan.InFreightTrial(ctx)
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
	// FreightLayout 保存补槽和收发隔离的试排顺序，不作为验收数据。
	FreightLayout *FreightLayoutHint `json:"-"`
	// receiverTrial 只在比较紧凑工地时短期持有。通过后由 receivers 记录需分图回放的实塔。
	receiverTrial *ProductionResult
	receivers     []receiverProof
	// CompactFleet 随实物凭证保留本次采用的工区调整；普通图和未修复的紧凑图为空。
	CompactFleet *CompactFleetRepair `json:",omitempty"`
	// IntakeTransfers 随实际施工图交付，按经纬度定位分图中的末端。
	IntakeTransfers   []IntakeTransfer `json:"-"`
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
	if input.Options.CompactMachineRows {
		plan, err := combineAdjacentWorks(ctx, input.Plan, input.Options.Setting)
		if err != nil {
			return ProductionResult{}, err
		}
		input.Plan = plan
	}
	if control, _ := ctx.Value(miningWitnessContextKey{}).(miningWitnessControl); control.prior != nil {
		used := false
		result, err := generateProduction(context.WithValue(ctx, miningWitnessUsedKey{}, &used), input)
		if err == nil || !used || ctx.Err() != nil || input.Options.singleLayoutAttempt() || input.Plan.SinglePlanet && industryplan.IsDeferredLayoutPower(err) {
			return result, err
		}
		// 回放影响后续制造或电网占位时，重新尝试原先不受凭证限制的全量搜索。
		return generateProduction(WithMiningWitness(ctx, nil), input)
	}
	return generateProduction(ctx, input)
}

// singleLayoutAttempt 只控制有整图后备的试排次数，不改变矿权、物料或供电验收。
func (o ProductionOptions) singleLayoutAttempt() bool {
	return o.ProbeSeparateShipments || o.ProbeArrivalLayout || o.ProbeCompactLayout
}

// generateProduction 按既有施工流程生成一颗星球；可选凭证只改变矿区试排入口。
func generateProduction(ctx context.Context, input ProductionRequest) (ProductionResult, error) {
	if receive, _ := ctx.Value(templatePerformanceKey{}).(func(int64, build.GenerationPerformance)); receive != nil {
		ctx = build.WithPerformance(ctx, func(p build.GenerationPerformance) { receive(input.Plan.PlanetID, p) })
	}
	maximize := input.Options.MaximizeMiningOutput && hasSolidMine(input.Plan.Mines)
	if input.Options.singleLayoutAttempt() {
		// 保留首轮的制造、接带和派船策略。合同矿机仍可满速出多带，已有扩采的工地仍试足额扩采。
		// 本次不再二分裁矿、反向出带或依次重排制造工区。原实接矿量由调用方逐项复核。
		input.Options.subdivision = firstFreightLayout(input)
		var expansion *clusterMining
		if maximize {
			expansion = &clusterMining{limit: math.MaxInt}
			if input.Options.RequiredMiningOnly {
				expansion.limit = 0
			}
		}
		if input.Options.ProbeCompactLayout && input.Options.CompactMachineRows && input.Options.CompactFleet == nil &&
			!input.Plan.SinglePlanet && !input.Plan.MaterialQuote() && !buildcore.CandidateBudgetLimited(ctx) {
			return probeCompactFleet(ctx, input, expansion)
		}
		return generate(ctx, input, nil, expansion)
	}
	if maximize {
		return generateWithClusterMining(ctx, input)
	}
	return generateWithLayoutRetries(ctx, input, nil)
}

// generateWithLayoutRetries 对每档扩采数量独立执行制造布局和回放后备，避免沿用上一档的试排状态。
func generateWithLayoutRetries(ctx context.Context, input ProductionRequest, expansion *clusterMining) (ProductionResult, error) {
	trial := &moduleSubdivision{retryFastSite: input.Plan.RetryFactoryTemplates}
	input.Options.subdivision = trial
	var measured map[int]int
	triedChild := false
	run := func() (ProductionResult, error) {
		result, err := generate(ctx, input, nil, expansion)
		var failure *Error
		if ctx.Err() == nil && !input.Options.retrySolidMineProjection && errors.As(err, &failure) && failure.Code == "PLANET_MINING_PROJECTION" {
			// 只重跑已证实投影改变覆盖的这颗星，守边重试不沿用原矿路凭证或制造回放游标。
			input.Options.retrySolidMineProjection = true
			ctx = WithMiningWitness(ctx, nil)
			trial.placed, trial.replayed = 0, manufacturingPlacementKey{}
			trial.usedFastSite, trial.usedGroupReplay, trial.used = false, false, false
			trial.quotedParts = nil
			result, err = generate(ctx, input, nil, expansion)
		}
		parts := trial.quotedParts
		trial.quotedParts = nil
		// 原行可能已拆为多个工区。只有能核对整座塔的带口、设备和机位，才先在本星缩小对应工区。
		if err != nil && parts != nil && !triedChild && !input.Plan.SinglePlanet && !input.Options.ProbeSeparateShipments {
			if sizes := parts.proposal(ctx, input.Plan, err); len(sizes) > 0 {
				triedChild = true
				fixed, issue := retryQuotedFleet(ctx, input, expansion, sizes)
				if ctx.Err() != nil {
					return ProductionResult{}, ctx.Err()
				}
				if errors.Is(issue, context.Canceled) || errors.Is(issue, context.DeadlineExceeded) {
					return ProductionResult{}, issue
				}
				if issue == nil && fixed.Blueprint != "" {
					return fixed, nil
				}
			}
		}
		if err != nil && input.Options.repairMeasuredBlocks(ctx) && !input.Plan.MaterialQuote() && !input.Plan.SinglePlanet && !buildcore.CandidateBudgetLimited(ctx) {
			measured = industryplan.AccumulateFleetSplits(ctx, input.Plan, err, measured)
		}
		return result, err
	}
	result, err := run()
	if err != nil && (trial.usedFastSite || trial.usedGroupReplay || trial.used) {
		// 已实测并接通的制造布局可以先试补机组。分工层保留未缩区、未回放的原合同后备。
		if deferred := industryplan.DeferFastLayoutPower(ctx, err); deferred != nil {
			return result, deferred
		}
		if probe := industryplan.ProbeSharedTower(ctx, input.Plan, err); probe != nil {
			return result, probe
		}
		if industryplan.DeferFastLayoutFleet(ctx, err) {
			return result, err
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
		var issue *industryplan.LocalFleetError
		probe := input.Plan.CanRelocate && input.Plan.DeferFactoryFallback && !input.Plan.SinglePlanet &&
			!input.Plan.RetryFactoryTemplates && !trial.retryFastSite && !trial.retryGroupReplay &&
			!buildcore.CandidateBudgetLimited(ctx) && errors.As(err, &issue)
		result, err = trial.retryWholeLayout(ctx, probe, run)
	}
	// 小工区和整块的瓶颈可能来自两道工序。按行合并已确认的带口，只再试一次，
	// 所有设备、矿路、船队、电网和最终几何由 generate 完整复核。失败保留原退件。
	var overload *industryplan.LocalFleetError
	if len(measured) > 0 && ctx.Err() == nil && errors.As(err, &overload) {
		industryplan.BeforeFactorySplit(ctx)
		if ctx.Err() != nil {
			return ProductionResult{}, ctx.Err()
		}
		input.Options.subdivision = &moduleSubdivision{measured: measured, reported: trial.reported, retryGroupReplay: true, retryFastSite: true}
		repaired, retry := generate(ctx, input, nil, expansion)
		if retry == nil {
			return repaired, nil
		}
		if ctx.Err() != nil {
			return ProductionResult{}, ctx.Err()
		}
		// 此轮已完成分货、带口试拆及实测。仅向持有原合同的分货工位报告新图的实际欠电。
		if industryplan.MeasuredSeparateFreight(ctx) {
			if deferred := industryplan.DeferFastLayoutPower(ctx, retry); deferred != nil {
				return ProductionResult{}, deferred
			}
		}
		input.Options.subdivision = trial
	}
	// 避让水体和保护格后才知道哪些支脚得不到地基。先保留原采集和工序合同，
	// 放弃旧矿路，按现有地面重新选择矿机。失败时保留原始退件，不能把更严候选的缺口当作资源上限。
	var unsupported *Error
	if !input.Options.naturalMinePads && ctx.Err() == nil && errors.As(err, &unsupported) && unsupported.minePad {
		input.Options.naturalMinePads = true
		repaired, retry := generateWithLayoutRetries(WithMiningWitness(ctx, nil), input, expansion)
		if retry == nil {
			return repaired, nil
		}
		if ctx.Err() != nil {
			return ProductionResult{}, ctx.Err()
		}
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
	if issue, ok := err.(*Error); ok && issue.finalBelt != nil {
		// 只给原合同一次避让机会，不回放整组落点。失败保留首次撞对与原扩采数。
		if ctx.Err() != nil {
			return ProductionResult{}, ctx.Err()
		}
		input.Options.subdivision = &moduleSubdivision{avoidFinalBelt: issue.finalBelt, reported: trial.reported,
			retryGroupReplay: true, retryFastSite: trial.retryFastSite, retryWhole: trial.retryWhole}
		var placed int
		if expansion != nil {
			placed = expansion.placed
		}
		moved, moveErr := generate(ctx, input, nil, expansion)
		if moveErr == nil && moved.Blueprint != "" && ctx.Err() == nil {
			return moved, nil
		}
		if expansion != nil {
			expansion.placed = placed
		}
		if ctx.Err() != nil {
			return ProductionResult{}, ctx.Err()
		}
		if errors.Is(moveErr, context.Canceled) || errors.Is(moveErr, context.DeadlineExceeded) {
			return ProductionResult{}, moveErr
		}
	}
	return result, err
}

// retryWholeLayout 在机位退件后允许整块候选调整并列支路的尝试顺序。
// 只有实际采用过换序才需恢复原搜索。取消直接返回，已报告进度保持单调。
func (trial *moduleSubdivision) retryWholeLayout(ctx context.Context, probe bool, run func() (ProductionResult, error)) (ProductionResult, error) {
	trial.retryWhole, trial.placed = true, 0
	if !probe {
		return run()
	}
	original := *trial
	trial.probeForks = true
	result, err := run()
	trial.probeForks = false
	if err != nil && trial.changedFork && ctx.Err() == nil {
		original.reported = max(original.reported, trial.reported)
		*trial = original
		return run()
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
	// 跨星派船按本星用量配送。模板级远程请求会占用非配船塔的库存，并引入合同外的航线。
	if input.Plan.WarpDisabled || input.Plan.VesselsPerStation > 0 || len(input.Plan.OutboundFleet) != 0 {
		input.Options.Setting.RequestStationWarpers = false
	}
	if trial := input.Options.subdivision; trial != nil {
		defer func() {
			if entry := trial.pendingFast; entry != nil {
				jobs, _ := ctx.Value(templateJobsKey{}).(*templateJobs)
				jobs.placements.finishFast(entry, !input.Options.movingCompactModule() && resultCanPublishManufacturing(ctx, result, resultErr))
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
	input.Options.fixedSurveyOrder = sourceLoad != nil
	input.Options.scanShore = sourceLoad != nil && options.Profile != "low" && !buildcore.CandidateBudgetLimited(ctx)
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
	if expansion != nil && expansion.reverse && expansion.incumbent != nil && len(plan.Plan.Productions) > 0 && fixedClusterSources(plan.Mines) {
		stage("同堆扩采可行性")
		if !mayImproveBeforeFactory(ctx, request, input, mining, expansion.incumbent, catalog) {
			// 反向合同已固定，所有制造布局都不能再接出一台。仅向内部比较器返回未获选结果。
			return ProductionResult{Mining: mining}, nil
		}
	}
	baseMines := len(mining)
	stage("制造模板与传送带落位")
	if err := appendManufacturing(ctx, &request, input, &actual, catalog); err != nil {
		return ProductionResult{}, err
	}
	if options.movingCompactModule() && !options.CompactFleet.move(&request) {
		return ProductionResult{}, &Error{PlanetID: plan.PlanetID, Code: "PLANET_FACTORY_SITE", Message: "紧凑工区已改变，无法按原塔位缩短本地航程"}
	}
	stage("收发站与配船")
	if err := appendReceivingWithStock(ctx, &request, input, &actual, catalog); err != nil {
		return ProductionResult{}, err
	}
	if expansion != nil && expansion.limit > 0 {
		stage("固体矿堆扩采")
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
	if slices.ContainsFunc(mining, func(row MiningCoverage) bool { return row.FacilityID == 2301 || row.FacilityID == 2316 }) {
		points := miningVeinPoints(&request, input)
		request.solidMineProjection = &solidMineProjection{points, indexVeinNeighborhoods(points, minerScanRadius)}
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
	if !options.ConsolidateIntakes || !tryConsolidateInbound(ctx, &request, input, &actual) {
		if err := configureFleetCharging(&request, plan, &actual); err != nil {
			return ProductionResult{}, err
		}
	}
	if plan.MaterialQuote() && plan.DirectChargeMW > 0 {
		if err := checkDirectStartupPower(&request, &actual, plan.DirectChargeMW); err != nil {
			return ProductionResult{}, err
		}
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
		configureFleetWarp(building, plan)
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
	if err := applyOrbitSettings(&request, plan, actual); err != nil {
		return fail(0, "PLANET_FLEET_ROUTE", err.Error())
	}
	review := &planetGeometryReview{rows: plan.Plan.Productions}
	output, request, err := buildProductionGeometry(context.WithValue(ctx, planetGeometryKey{}, review), request, plan, catalog)
	if err != nil {
		return ProductionResult{}, err
	}
	// 本星上限约束全部实装星际塔。发货、收货、补给及仓储可能在原估价后分别增塔。
	if limit := options.MiningStationLimit; limit > 0 && output.StationCount > limit {
		if optionalMines > 0 {
			return fail(0, "PLANET_MINING_STATIONS", "扩采矿机接驳后超过本星物流塔数量上限")
		}
		return fail(0, "PLANET_FLEET_SITE", fmt.Sprintf("本星实际需要 %d 座星际物流站，超过设定的 %d 座上限", output.StationCount, limit))
	}
	base := ProductionResult{Result: output, Actual: actual, Mining: mining, CompactFleet: options.CompactFleet, IntakeTransfers: request.intakeTransfers, RequiredGridMW: request.requiredGridMW, terminalPoleShift: request.finalPoleShift,
		miningWitness: captureMiningWitness(ctx, input, request, mining)}
	base.FreightLayout = freightLayoutHint(input)
	base.receiverTrial = tryReceiverTrial(ctx, &request, input, base)
	return base, ctx.Err()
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
		if occupiedObject(obj, radius, index, &projection) || index.savedBeltConflict(obj, catalog) {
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
