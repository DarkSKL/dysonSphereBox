package industryworkspace

// 文件职责：衔接固定存档、量化求解、逐星几何与最终产能复核。使用：生成工作区施工包。
// 边界：只发布本单获选结果，回放凭证不能替代当前合同的实物核验。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"runtime"
	"slices"
	"sort"
	"sync"
	"weak"

	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/layoutgpu"
	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

// verifiedConstruction 将可粘贴的施工次序与对应星球的核验结果一并保留。
type verifiedConstruction struct {
	compact bool // 获选工地重建时沿用已验收的制造行策略。
	// 补充接货能力时沿用已通过的共塔约束和采矿方式。
	triedIntakes           bool
	relayExports           []int
	separate               [][2]int
	isolated, requiredOnly bool
	singleCargo            bool
	preferDirectInbound    bool
	nearbyFreight          bool
	freightBlocks          []string // 只保留收发试排已验收的施工顺序，后续重建使用当前物料合同。
	arrivals               map[int][]float64
	warehouses             map[int]int
	sailings               []industryplan.Route
	layout                 planet.ProductionResult
	parts                  []ConstructionPart
	// witness 与原图一起保存经过完整验证的矿机接驳，可传给下一档。
	witness *planet.MiningWitness
	// searchHints 记录实际通过的制造搜索档位，仅供获选工地扩采恢复。
	searchHints factorySearchHints
}

// expansionMiningHandle 职责：换档时只强持有已验矿路。使用：采集预检和正式施工共用。
// 边界：存在施工回执但无独立矿路时保留空句柄，维持原分工与无凭证后备的搜索次序。
type expansionMiningHandle struct {
	witness *planet.MiningWitness
}

// ExpansionMiningHandle 职责：为分工换档提取只读矿路。使用：由规划器在已有实接矿量时调用。
// 边界：不携带旧图纸或物流数据，空回执不提供可回放的实体。
func (v *verifiedConstruction) ExpansionMiningHandle() any {
	if v == nil {
		return nil
	}
	return expansionMiningHandle{witness: v.witness}
}

// sourceReceiptKey 职责：按合同、矿路身份及预检模式隔离采集回执。使用：单次生成内查询和写入。
// 边界：弱指针只作身份比较，旧回执不能延长矿路寿命，地址复用也不能命中旧矿路。
type sourceReceiptKey struct {
	contract string
	witness  weak.Pointer[planet.MiningWitness]
	batch    bool // 联合回执含后续矿种，且能触发满速复勘。
}

// newSourceReceiptKey 职责：把本轮矿路绑定到预检键。使用：同一凭证可重复查询。
// 边界：空凭证对应零值弱指针，实际预检依然使用调用方持有的强引用。
func newSourceReceiptKey(contract string, witness *planet.MiningWitness, batch bool) sourceReceiptKey {
	return sourceReceiptKey{contract: contract, witness: weak.Make(witness), batch: batch}
}

// sourceSiteKey 标识采集预检的实体输入；同一任务内可复用选址结论，发船量、库存和工厂带口仍由整星实装核验。
func sourceSiteKey(p industryplan.PlanetPlan) (string, error) {
	type sourceSites struct {
		Planet                              int64
		Mines                               []sourceMine
		Receivers                           int
		HasReceivers                        bool
		Lenses, ImportLenses, ExportPhotons bool
	}
	exports := sourceExportItems(p)
	contract := sourceSites{Planet: p.PlanetID, Mines: sourceMiningSites(p, exports)}
	if receivers := p.Photons; receivers != nil {
		contract.HasReceivers = true
		contract.Receivers, contract.Lenses = receivers.Count, receivers.LensRatePerMinute > 0
		contract.ExportPhotons = exports[1208]
		for _, port := range p.Ports {
			if contract.Lenses && port.Kind == "import" && port.ItemID == 1209 {
				contract.ImportLenses = true
			}
		}
	}
	key, err := json.Marshal(contract)
	return string(key), err
}

// solidMiningTotals 职责：按矿种汇总实接速率和已知的去重储量。使用：调拨与交付都从本次施工或缓存回放的矿机明细重新计算。
// 边界：共采矿机各有产能，储量只计首次覆盖量。同种固矿只要有一台缺少有效余量，就不提供该矿种的总储量。
func solidMiningTotals(mining []planet.MiningCoverage) (map[int]float64, map[int]int64) {
	connected, covered := make(map[int]float64), make(map[int]int64)
	unknown := make(map[int]bool)
	for _, mine := range mining {
		if mine.FacilityID != 2301 && mine.FacilityID != 2316 {
			continue
		}
		item, fresh := mine.ItemID, mine.NewCoveredItems
		connected[item] += mine.RatePerMinute
		if mine.CoveredItems == nil || fresh < 0 || fresh > *mine.CoveredItems || fresh > math.MaxInt64-covered[item] {
			unknown[item] = true
			continue
		}
		covered[item] += fresh
	}
	for item := range unknown {
		delete(covered, item)
	}
	return connected, covered
}

// Generate 编排一次完整计算。布局回传的实物证据和蓝图由同一候选携带，只发布最终获选版本。
func Generate(ctx context.Context, req Request, selection Selection, world industryplan.World, snapshot *saveanalysis.Snapshot, progress func(industryplan.Progress)) (*Bundle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	targets, err := quant.ProjectIndustryTargets(req.Planning.Quant.Targets)
	if err != nil {
		return nil, err
	}
	req.Planning.Quant.Targets = targets
	tech, changes, err := applySnapshotTechnology(&req, snapshot)
	if err != nil {
		return nil, err
	}
	req.Planning.ConstructionInserterLevel = req.Options.InserterLevel
	req.Planning.ConstructionBeltLevel = req.Options.BeltLevel
	if tech != nil {
		req.Planning.ConstructionDroneCargo = tech.DroneCargo
	}
	if tech != nil && tech.BlueprintLimit <= 0 {
		return nil, fmt.Errorf("这个存档尚未解锁建筑蓝图，请解锁蓝图科技后重新读取存档")
	}
	ctx, metrics := industryplan.WithLayoutMetrics(ctx)
	dataset, err := quant.LoadVanillaDataset(req.Planning.Quant.Dataset)
	if err != nil {
		return nil, err
	}
	// 实际候选总数只做诊断计数；任务时间窗在可恢复检查点暂停，不能由前一颗星耗尽后续星的机会。
	limit := 0
	ctx, geometryBudget := planet.WithCandidateBudget(ctx, limit)
	ctx = planet.WithTemplateCache(ctx)
	if req.Options.Foundation == "planet" {
		ctx = planet.WithFoundationCache(ctx)
	}
	if req.Planning.DevelopFully {
		ctx = planet.WithManufacturingPrefixReplay(ctx)
	}
	var gpu *layoutgpu.Session
	if req.Options.UseGPU {
		ctx, gpu = layoutgpu.WithSession(ctx)
		defer gpu.Close()
	}
	configureLayoutWorkers(&world, req.Planning.Profile, buildcore.CandidateBudgetLimited(ctx), runtime.GOMAXPROCS(0))
	remoteGroup := snapshot.FreeRemoteGroup()
	sites := make(map[int64]Site, len(selection.Sites))
	for _, s := range selection.Sites {
		sites[s.ID] = s
	}
	maximizeMiningOutput := req.Planning.Mining.MaximizeOutput && (req.Planning.EnableMining == nil || *req.Planning.EnableMining)
	splitterAvailable, splitterLocked := deliverySource(dataset, 2020, snapshot.RecipeUnlocked)
	labLimit := constructionLabLimit(tech.LabStackLimit(), req.Planning.Quant.Settings.StackResearchLab)
	// 只认真实存档已解锁的行星站制造配方。模拟科技不授予换塔资格。
	availablePLS, lockedPLS := deliverySource(dataset, 2103, snapshot.RecipeUnlocked)
	compactSites := make(map[int64]bool)
	receiverTrials := false
	compactRepairs := make(map[int64]*planet.CompactFleetRepair)
	planetInput := func(ctx context.Context, p industryplan.PlanetPlan) (planet.ProductionRequest, error) {
		if err := ctx.Err(); err != nil {
			return planet.ProductionRequest{}, err
		}
		detail, err := snapshot.PlanningPlanetDetail(ctx, p.PlanetID)
		if err != nil {
			return planet.ProductionRequest{}, err
		}
		options := planet.ProductionOptions{
			RemoteGroup: remoteGroup,
			Name:        sites[p.PlanetID].Name, GameVersion: selection.GameVersion,
			Foundation: req.Options.Foundation, Fuel: req.Options.Fuel, Profile: req.Planning.Profile,
			OrbitalCollectors:    req.Planning.EnableOrbitalCollectors != nil && *req.Planning.EnableOrbitalCollectors,
			MaximizeMiningOutput: maximizeMiningOutput,
			AllowStationPair:     splitterAvailable && !splitterLocked,
			MiningStationLimit:   req.Planning.Logistics.MaxStationsPerPlanet,
			Setting: build.Setting{
				NeedPower: &req.Options.Power, EnableIntermediateBuffer: req.Options.Buffer,
				BeltLv: req.Options.BeltLevel, InserterLv: req.Options.InserterLevel,
			},
		}
		if p.ManualRoutes {
			options.RemoteGroup = 0
		}
		if tech != nil {
			options.DroneCargo, options.DroneSpeed = tech.DroneCargo, tech.DroneSpeed
			options.PlanetaryReceivers = receiverTrials && len(p.Plan.Productions) > 0
		}
		if labLimit < buildcore.DefaultLabLayers {
			options.Setting.MaxLays = labLimit
		}
		if compactSites[p.PlanetID] {
			options.CompactFleet = compactRepairs[p.PlanetID]
			options.CompactMachineRows = true
			options.Setting.MaxLays = labLimit
		}
		return planet.ProductionRequest{Plan: p, Resources: detail, Options: options}, nil
	}
	if req.Planning.DevelopFully && req.Options.BeltLevel == 1 && req.Options.Foundation == "none" {
		world.FixedMiningUpper = func(ctx context.Context, domain []industryplan.Planet, item int, mining industryplan.MiningSettings) (map[int64]float64, error) {
			return fixedMiningCapacity(ctx, domain, item, mining, selection.SnapshotID, world.LayoutWorkers, planetInput)
		}
	}
	sourceError := func(p industryplan.PlanetPlan, err error) error {
		var failure *planet.Error
		if errors.As(err, &failure) && failure.Code == "PLANET_MINING_SITE" {
			return &industryplan.SourcePlacementError{
				ItemID: failure.Item, Err: err, AvailableRatePerMinute: failure.AvailableRatePerMinute,
				OtherMines:  failure.SurveyShortfalls(),
				Description: fmt.Sprintf("在%s采集%s时，%s", sites[p.PlanetID].Name, dataset.ByID[failure.Item].Name, failure.Message),
			}
		}
		return err
	}
	// 矿机与接收器按实体输入记住成功及确定的缺口。调整外运目的地后仍重新计算真实货流、仓储和供电。
	type sourceReceipt struct {
		load planet.SourceLoad
		err  error
	}
	// 只有勾选充分开发与最大化矿机的订单允许留存和尝试上档已核验实体。
	miningWitnesses := req.Planning.DevelopFully && maximizeMiningOutput
	witnessFor := func(ctx context.Context, id int64) *planet.MiningWitness {
		if miningWitnesses {
			if prior, ok := industryplan.ExpansionMiningArtifact(ctx, id).(expansionMiningHandle); ok {
				return prior.witness
			}
		}
		return nil
	}
	var checkedSources sync.Map
	var serialFailures, batchFailures sourceFailureCache
	world.CheckSourceSites = func(ctx context.Context, p industryplan.PlanetPlan) error {
		if len(p.Mines) == 0 && p.Photons == nil {
			return (planet.SourceLoad{}).CheckManufacturingPower(p, req.Options.InserterLevel)
		}
		contract, err := sourceSiteKey(p)
		if err != nil {
			return err
		}
		witness := witnessFor(ctx, p.PlanetID)
		// 当前调用强持有凭证直至预检结束，历史回执只保留身份。
		defer runtime.KeepAlive(witness)
		key := newSourceReceiptKey(contract, witness, industryplan.BatchSourceSurvey(ctx))
		miningFailures := &serialFailures
		if key.batch {
			miningFailures = &batchFailures
		}
		if previous, ok := checkedSources.Load(key); ok {
			receipt := previous.(sourceReceipt)
			if receipt.err != nil {
				return receipt.err
			}
			return receipt.load.CheckManufacturingPower(p, req.Options.InserterLevel)
		}
		mines := sourceMiningSites(p, sourceExportItems(p))
		if witness == nil && ctx.Err() == nil {
			if failure := miningFailures.lookup(p.PlanetID, mines); failure != nil {
				return sourceError(p, failure)
			}
		}
		input, err := planetInput(ctx, p)
		if err != nil {
			return err
		}
		surveyCtx := ctx
		if witness != nil {
			surveyCtx = planet.WithMiningWitness(ctx, witness)
		}
		load, err := planet.SurveySourceLoad(surveyCtx, input)
		if witness != nil && ctx.Err() == nil && err == nil && load.CheckManufacturingPower(p, req.Options.InserterLevel) != nil {
			load, err = planet.SurveySourceLoad(ctx, input)
		}
		if failure := planet.MiningFailureRangeFromError(err); failure != nil && witness == nil && ctx.Err() == nil {
			miningFailures.remember(p.PlanetID, mines, failure)
		}
		err = sourceError(p, err)
		var placement *industryplan.SourcePlacementError
		if ctx.Err() == nil && (err == nil || errors.As(err, &placement)) {
			checkedSources.Store(key, sourceReceipt{load, err})
		}
		if err != nil {
			return err
		}
		return load.CheckManufacturingPower(p, req.Options.InserterLevel)
	}
	construction, _ := ctx.Value(constructionTaskKey{}).(*ConstructionTask)
	var sheetLimits constructionLimits
	if tech != nil {
		sheetLimits = constructionLimits{Enabled: true, MaxBuildings: tech.BlueprintLimit, MaxFoundation: tech.FoundationLimit}
	}
	// 试排和最终同堆扩采共用整星施工、核验与分图。带指定矿路的回放不写入无凭证的施工缓存。
	buildSite := func(ctx context.Context, input planet.ProductionRequest, witness *planet.MiningWitness) (industryplan.PlanetActual, error) {
		p := input.Plan
		var err error
		var verified verifiedConstruction
		var key constructionKey
		var cacheable, reused bool
		needsWitness := miningWitnesses && hasWitnessMiner(p.Mines)
		// 试排附带未冻结的换塔备选，不能在启用后从仅保存原图的缓存跳过这一步。
		if !input.Options.PlanetaryReceivers && witness == nil && len(input.Options.RelayExports) == 0 && construction != nil && len(input.Options.SailingRoutes) == 0 && !buildcore.CandidateBudgetLimited(ctx) {
			key, cacheable = siteConstructionKey(ctx, selection, input, sheetLimits)
			if cacheable {
				verified, reused = construction.load(ctx, key, needsWitness)
			}
		}
		if !reused {
			layoutCtx := ctx
			if needsWitness {
				layoutCtx = planet.WithMiningWitness(ctx, witness)
			}
			verified.layout, err = planet.Generate(layoutCtx, input)
			verified.witness = verified.layout.MiningWitness()
		}
		if err != nil {
			var failure *planet.Error
			if errors.As(err, &failure) && failure.Code == "PLANET_GEOMETRY" {
				return industryplan.PlanetActual{}, &industryplan.SiteGeometryError{Err: err}
			}
			return industryplan.PlanetActual{}, sourceError(p, err)
		}
		built := &verified.layout
		if built.StationCount < p.StationCount {
			return industryplan.PlanetActual{}, fmt.Errorf("星球 %d 需要 %d 座星际物流站，实际布置 %d 座", p.PlanetID, p.StationCount, built.StationCount)
		}
		if len(p.OutboundFleet) > 0 && len(built.Actual.Fleet) == 0 {
			return industryplan.PlanetActual{}, fmt.Errorf("星球 %d 的实际蓝图缺少出口货物的逐塔配船记录", p.PlanetID)
		}
		// 初建、复用和扩采均须核对本次合同，缺失的实物回执不能流入分图或施工缓存。
		if err := industryplan.CheckSiteWitness(p, built.Actual); err != nil {
			return industryplan.PlanetActual{}, err
		}
		actual := built.Actual
		if miningWitnesses {
			actual.ConnectedMining, actual.CoveredMining = solidMiningTotals(built.Mining)
			if err := industryplan.CheckMiningCoverage(p, actual); err != nil {
				return industryplan.PlanetActual{}, err
			}
		}
		if n := len(input.Resources.RelayZones); n > 0 {
			actual.Warnings = append(actual.Warnings, fmt.Sprintf("已绕开存档中的 %d 处黑雾基地或其落地区。若施工前基地位置发生变化，请读取新存档重算。", n))
		}
		if !reused {
			verified.parts = []ConstructionPart{{Code: built.Blueprint, Buildings: built.BuildingCount, FoundationCells: built.FoundationCells, Kind: "whole"}}
			if sheetLimits.Enabled && (built.BuildingCount > sheetLimits.MaxBuildings || built.FoundationCells > sheetLimits.MaxFoundation) {
				verified.parts, err = splitConstructionBlueprintAt(ctx, built.Blueprint, sheetLimits.MaxBuildings, sheetLimits.MaxFoundation, &built.Anchor.Latitude)
				if err != nil {
					return industryplan.PlanetActual{}, fmt.Errorf("%s的施工蓝图超过存档科技限制：%w", sites[p.PlanetID].Name, err)
				}
			}
			if cacheable {
				construction.remember(ctx, key, verified)
			}
			// 施工缓存已读取原图。分图后只交付各张独立编码的图纸，与命中缓存的回执一致。
			if len(verified.parts) > 0 && verified.parts[0].Kind != "whole" {
				built.Blueprint = ""
			}
		}
		// Planets 保留原分工，验证器收到的副本才有制造搜索提示。命中施工缓存时同样按本次输入绑定。
		verified.compact = input.Options.CompactMachineRows
		verified.triedIntakes = input.Options.ConsolidateIntakes
		verified.relayExports = slices.Clone(input.Options.RelayExports)
		verified.searchHints = factorySearchHintsFor(p)
		verified.separate, verified.isolated, verified.requiredOnly, verified.arrivals = input.Options.SeparateExportPairs, input.Options.IsolateInbound, input.Options.RequiredMiningOnly, input.Options.ArrivalRates
		// 补收货槽时只回放这次明确要求的分航向重排。整星轨道合同在验收时另取。
		verified.sailings = input.Options.SailingRoutes
		verified.warehouses = input.Options.ArrivalWarehouses
		verified.singleCargo = input.Options.SingleVesselCargo
		verified.preferDirectInbound = input.Options.PreferDirectInbound
		verified.nearbyFreight = input.Options.NearbyFreight
		if input.Options.ProbeArrivalLayout {
			verified.freightBlocks = p.BlockIDs
		}
		actual.Artifact = &verified
		return actual, nil
	}
	validator := func(ctx context.Context, p industryplan.PlanetPlan) (industryplan.PlanetActual, error) {
		input, err := planetInput(ctx, p)
		if err != nil {
			return industryplan.PlanetActual{}, err
		}
		input.Options.RequiredMiningOnly = miningWitnesses && hasWitnessMiner(p.Mines)
		input.Options.NearbyFreight = p.NearbyExportRelays
		if p.SplitFreightQuote || industryplan.MeasuredSeparateFreight(ctx) {
			input.Options.SingleVesselCargo = true
			separateVesselDemand(&input)
		}
		return buildSite(ctx, input, witnessFor(ctx, p.PlanetID))
	}
	ctx, stageWarmDevelopment := construction.withWarmDevelopment(ctx, req, selection)
	commission := func(ctx context.Context, p industryplan.PlanetPlan, quoted industryplan.PlanetActual) (industryplan.PlanetActual, error) {
		base, ok := quoted.Artifact.(*verifiedConstruction)
		if !ok || base == nil || len(base.parts) == 0 || p.MaterialQuote() {
			return industryplan.PlanetActual{}, fmt.Errorf("星球 %d 缺少已核对的工区或完整运输合同", p.PlanetID)
		}
		base.searchHints.restore(&p)
		input, err := planetInput(ctx, p)
		if err != nil {
			return industryplan.PlanetActual{}, err
		}
		input.Options.RequiredMiningOnly = miningWitnesses && hasWitnessMiner(p.Mines)
		return buildFreightSite(ctx, input, base.witness, nil, buildSite)
	}
	plan, err := industryplan.PlanWithFreight(ctx, req.Planning, world, validator, commission, progress)
	if err != nil {
		return nil, err
	}
	// 工地合并只使用合同矿机的实际余量。分工确定后再对获选工地尝试同堆扩采。
	if miningWitnesses && permitsConstructionExport(true, plan) {
		if err := expandSelectedMining(ctx, plan, world.LayoutWorkers, planetInput, buildSite, metrics, progress); err != nil {
			return nil, err
		}
		plan.ReconcileExpandedFleet()
		// 此时原图已实测同堆扩采和反向出带。调拨候选也须走完整施工，保留旧图直到逐项验收通过。
		rebuild := func(ctx context.Context, site industryplan.PlanetPlan, previous industryplan.PlanetActual) (industryplan.PlanetActual, error) {
			base, _ := previous.Artifact.(*verifiedConstruction)
			if base == nil || len(base.parts) == 0 {
				return industryplan.PlanetActual{}, fmt.Errorf("星球 %d 缺少扩采后的施工回执", site.PlanetID)
			}
			base.searchHints.restore(&site)
			input, err := planetInput(ctx, site)
			if err != nil {
				return industryplan.PlanetActual{}, err
			}
			return buildFreightSite(ctx, input, base.witness, base, buildSite)
		}
		plan = industryplan.ReviewExpandedMining(ctx, req.Planning, world, plan, rebuild, progress)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	// 只为已经选定航向与工序的工地做收发隔离。早期报价还可能换线，不能据此改变整单的供货量。
	var beforeTransfers *freightCheckpoint
	// 末端中转实收不足时，先只让该星恢复直收，保留其他星已经验收的进料合并。
	directIntakes := map[int64]bool{}
	retiredArrivals := retiredRelays{}
	settle := func(ctx context.Context, input planet.ProductionRequest, witness *planet.MiningWitness) (industryplan.PlanetActual, error) {
		separateVesselDemand(&input)
		base, _ := plan.Actuals[input.Plan.PlanetID].Artifact.(*verifiedConstruction)
		if base == nil {
			return industryplan.PlanetActual{}, fmt.Errorf("星球 %d 缺少选定工地的施工回执", input.Plan.PlanetID)
		}
		if beforeTransfers != nil {
			input.Options.ConsolidateIntakes = !directIntakes[input.Plan.PlanetID]
			input.Options.RelayExports = base.relayExports
		}
		return buildFreightSite(ctx, input, witness, base, buildSite)
	}
	// 同批工地只读冻结的合同，收齐后由调度器一次写回。低档或共享有限搜索预算时仍按原序独占。
	freightWorkers := world.LayoutWorkers
	if req.Planning.Profile == "low" || buildcore.CandidateBudgetLimited(ctx) {
		freightWorkers = 1
	}
	var beforeCompact *freightCheckpoint
	if permitsConstructionExport(req.Planning.DevelopFully, plan) && !buildcore.CandidateBudgetLimited(ctx) {
		receiverTrials = tech != nil && availablePLS && !lockedPLS
		originalSites := checkpointFreight(plan, nil, nil, false)
		// 工区压缩、独立分货、中转和补仓共用当前算力档的核验上限。各批次仍严格串行，
		// 航程重签、收发冲突重算及供电联动不参与同批派工。
		if req.Planning.Profile != "low" {
			freightWorkers = max(freightWorkers, world.LayoutVerificationWorkers)
		}
		if err := preferCompactFactories(ctx, &plan, freightWorkers, labLimit, planetInput, buildSite, progress); err != nil {
			return nil, err
		}
		for id, actual := range plan.Actuals {
			if built, ok := actual.Artifact.(*verifiedConstruction); ok && built != nil && built.compact {
				compactSites[id] = true
				compactRepairs[id] = built.layout.CompactFleet
				beforeCompact = originalSites
			}
		}
	}
	// 配船、补仓可能重建整星。只在分图前取出最新候选，避免下一轮用原塔覆盖行星站。
	var beforeReceivers *freightCheckpoint
	receiversAdopted := false
	if receiverTrials {
		beforeReceivers = checkpointFreight(plan, nil, nil, false)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// 只在生产和采矿方案确定后比较接货中转。保留原合同，直到逐塔首次及所有补仓重建均通过。
	prepareFreight := func() error {
		if !permitsConstructionExport(req.Planning.DevelopFully, plan) || len(plan.Routes) == 0 {
			return nil
		}
		if err := preferSeparateShipments(ctx, &plan, freightWorkers, planetInput, settle, progress); err != nil {
			return err
		}
		exportCtx := ctx
		if beforeTransfers != nil {
			// 原图及完整重排路径均在。先比较实测构型，若中转整案未通过，恢复原合同后仍会完整试排。
			exportCtx = context.WithValue(ctx, exportTrialKey{}, true)
		}
		if err := reconcileExportTowers(exportCtx, &plan, planetInput, settle, progress); err != nil {
			return err
		}
		if beforeTransfers != nil {
			return preferStationTransfers(ctx, &plan, freightWorkers, snapshot.FreeRemoteGroups(), planetInput, buildSite, progress)
		}
		return nil
	}
	allowTransfers := permitsConstructionExport(req.Planning.DevelopFully, plan) && len(plan.Routes) > 0 && len(plan.Planets) > 0 && plan.Planets[0].ManualRoutes && !buildcore.CandidateBudgetLimited(ctx)
	if allowTransfers {
		beforeTransfers = checkpointFreight(plan, nil, nil, false)
	}
	groupOverloaded, concentrated := false, false
	repairs := arrivalRepairs{}
	separated := map[int64]bool{}
	var original *Bundle
	var sailingSlots arrivalRepairs
	var beforeDirect *freightCheckpoint
	publications := make(sheetPublications)
	// 每轮只发布一份完整候选。返回空包且无错误时，已换成需要重新分图验收的新船单。
	publish := func() (*Bundle, error) {
		if beforeReceivers != nil {
			if preferReceiverSites(ctx, &plan, sheetLimits) {
				receiversAdopted = true
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		if progress != nil {
			progress(industryplan.Progress{Phase: "packaging"})
		}
		report := Report{
			Development: plan.Development,
			SaveName:    selection.SaveName, Technology: tech, TechnologyChanges: changes, LayoutMetrics: *metrics,
			AchievedTargets: plan.AchievedTargets, ExtraTargets: plan.ExtraTargets, ByproductProducts: plan.ByproductProducts, ExpansionNote: plan.ExpansionNote,
			SnapshotID: selection.SnapshotID, Tick: selection.Tick, GameVersion: selection.GameVersion,
			Status: plan.Status, CenterPlanetID: plan.CenterPlanetID, StoragePlanetID: plan.StoragePlanetID,
			LimitStage: plan.LimitStage, ResourceGaps: plan.ResourceGaps, ExternalPhotonSupply: plan.ExternalPhotonSupply,
			Targets: req.Planning.Quant.Targets, Profile: req.Planning.Profile, Preference: plan.Preference, ScoreBasis: plan.ScoreBasis,
			Candidates: plan.Candidates, Repairs: plan.Repairs, LayoutCandidates: geometryBudget.Used(), ResourcesInspected: plan.ResourcesInspected,
			Routes: plan.Routes, External: plan.External, Warnings: plan.Warnings, Planets: []PlanetSheet{},
		}
		if gpu != nil {
			device := gpu.Report()
			report.GPU = &device
		}
		report.ExportName = productionName(dataset, report.Targets, report.AchievedTargets)
		if len(changes) > 0 && report.Status == "ready" {
			report.Status = "conditional"
		}
		if report.Profile == "" {
			report.Profile = "standard"
		}
		b := &Bundle{snapshot: snapshot, Request: req, Plan: plan, Report: report, Codes: map[int64]string{}, TemplateMetrics: planet.TemplateCacheMetrics(ctx)}
		b.Plan.Planets = slices.Clone(plan.Planets)
		b.Report.External = slices.Clone(plan.External)
		b.Report.Warnings = slices.Clone(plan.Warnings)
		manualRoutes := len(plan.Planets) > 0 && plan.Planets[0].ManualRoutes
		for _, route := range b.Report.Routes {
			if route.VesselLoad <= 0 {
				continue
			}
			if permitsConstructionExport(req.Planning.DevelopFully, plan) {
				b.freight = &freightManifest{towers: make(map[int64][]*freightTower)}
			}
			if remoteGroup != 0 && !manualRoutes {
				b.Report.RemoteGroup = bits.TrailingZeros64(remoteGroup) + 1
			} else {
				reason := "没有可确认的空闲物流站组。"
				if groupOverloaded {
					reason = "共组会让不同来源同时发船，超出实装槽位的接收容量。"
				} else if manualRoutes {
					reason = "同一物品有多个发送和接收地点，共组会允许计划外配对。"
				}
				b.Report.Warnings = append(b.Report.Warnings, reason+"新塔已设为指定航线，请按施工说明中的站对清单核对。")
				if b.Report.Status == "ready" {
					b.Report.Status = "conditional"
				}
			}
			break
		}
		var publishErr error
		for index, p := range plan.Planets {
			site := sites[p.PlanetID]
			sheet := PlanetSheet{
				OutboundVesselMW: p.OutboundVesselMW,
				Modules:          len(p.Plan.Productions), Photons: p.Photons,
				ID: p.PlanetID, Name: site.Name, Star: site.Star, Stations: p.StationCount, Vessels: p.VesselCount,
				Mines: append([]industryplan.Mine(nil), p.Mines...), PowerMW: p.Plan.PowerMW, Ports: p.Ports,
			}
			if actual, ok := plan.Actuals[p.PlanetID]; ok {
				verified, ok := actual.Artifact.(*verifiedConstruction)
				if !ok || verified == nil || len(verified.parts) == 0 {
					publishErr = fmt.Errorf("星球 %d 的已核验布局缺少蓝图", p.PlanetID)
					break
				}
				result := &verified.layout
				sheet.Longitude, sheet.Latitude, sheet.Direction = result.Anchor.Longitude*180/math.Pi, result.Anchor.Latitude*180/math.Pi, result.Direction
				sheet.Buildings, sheet.Areas, sheet.FoundationCells = result.BuildingCount, result.AreaCount, result.FoundationCells
				sheet.SoilEstimateKnown, sheet.SoilLowerBound, sheet.SoilUpperBound = result.SoilEstimateKnown, result.SoilLowerBound, result.SoilUpperBound
				sheet.Warnings, sheet.Ports = slices.Clone(actual.Warnings), actual.Ports
				sheet.Stations, sheet.Power = result.StationCount+result.ReceiverCount(), actual.Power
				if n := result.ReceiverCount(); n > 0 {
					sheet.Warnings = append(sheet.Warnings, fmt.Sprintf("本星含 %d 座仅用于制造进料的行星物流站。保持原图货槽和充电设置，行星站不装机，仅由已配机的供货塔发货。", n))
				}
				if result.RequiredGridMW > 0 {
					b.recordRequiredGrid(p.PlanetID, result.RequiredGridMW)
				}
				sheet.Fleet = actual.Fleet
				sheet.Materials = sortedCounts(result.ItemCounts)
				sheet.StationStorage = sortedCounts(result.StationStorage)
				for _, item := range result.LocalDroneItems {
					b.Report.External = append(b.Report.External, industryplan.External{PlanetID: p.PlanetID, ItemID: item, Kind: "local-drones"})
					if b.Report.Status == "ready" {
						b.Report.Status = "conditional"
					}
				}
				installed := map[int]int{}
				connectedRate, coveredItems := solidMiningTotals(result.Mining)
				if !req.Planning.Mining.MaximizeOutput {
					connectedRate = nil
				}
				for _, mine := range result.Mining {
					sheet.MinePlacements = append(sheet.MinePlacements, MinePlacement{
						ItemID: mine.ItemID, FacilityID: mine.FacilityID, BuildingIndex: mine.BuildingIndex, VeinIDs: mine.VeinIDs, CoveredItems: mine.CoveredItems,
						Longitude: mine.Position.Longitude * 180 / math.Pi, Latitude: mine.Position.Latitude * 180 / math.Pi, RatePerMinute: mine.RatePerMinute,
					})
					installed[mine.ItemID]++
				}
				for i, mine := range sheet.Mines {
					sheet.Mines[i].ConnectedCapacityPerMinute = connectedRate[mine.ItemID]
					if n, ok := installed[mine.ItemID]; ok {
						sheet.Mines[i].Count = n
					}
					sheet.Mines[i].CoveredItems, sheet.Mines[i].AvailableMinutes = nil, nil
					if count, ok := coveredItems[mine.ItemID]; ok && mine.RatePerMinute > 0 {
						minutes := float64(count) / mine.RatePerMinute
						sheet.Mines[i].CoveredItems, sheet.Mines[i].AvailableMinutes = &count, &minutes
					}
				}
				if req.Planning.DevelopFully && len(result.Mining) > 0 && !site.Gas {
					detail, err := snapshot.PlanningPlanetDetail(ctx, p.PlanetID)
					if err != nil {
						return nil, err
					}
					sheet.Resources = resourceDevelopment(detail, result.Mining)
				}
				b.Plan.Planets[index].Mines = sheet.Mines
				if err := publications.add(ctx, b, &sheet, verified.parts); err != nil {
					publishErr = err
					break
				}
				if b.freight != nil {
					sheet.ExistingSlots = existingSlots(snapshot, p.PlanetID, result.LocalModes, nil, b.freight.towers[p.PlanetID]...)
				} else {
					sheet.ExistingSlots = existingSlots(snapshot, p.PlanetID, result.LocalModes, p.Ports)
				}
				if len(sheet.ExistingSlots) > 0 && b.Report.Status == "ready" {
					b.Report.Status = "conditional"
				}
			}
			b.Report.Planets = append(b.Report.Planets, sheet)
		}
		if publishErr == nil {
			b.annotateOrbitalSupply(world, sites, dataset)
		} else if original == nil {
			return nil, publishErr
		}
		if b.freight != nil {
			if publishErr == nil {
				publishErr = b.pairFreight(ctx)
			}
			if publishErr == nil && (original != nil || beforeDirect != nil) {
				publishErr = b.checkSailingPower(sailingSlots)
			}
			if err := publishErr; err != nil {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if original != nil {
					// 分船会改变各发收槽的整船取整。仅补新缺口，完整保留已经验收的原单。
					err = sailingSlots.repairSailingArrivals(ctx, b, err, func(missing arrivalShortfall) error {
						return addArrivalCapacity(ctx, &plan, missing, freightWorkers, planetInput, settle, progress)
					})
					if ctx.Err() != nil {
						return nil, ctx.Err()
					}
					if err == nil {
						return nil, nil
					}
					// 只有分图、重建或最终验收失败才回退。
					if progress != nil {
						progress(industryplan.Progress{Phase: "packaging", Trace: &industryplan.ProgressTrace{Kind: "sailing-fallback", Reason: err.Error()}})
					}
					b = original
					plan = b.Plan
				} else {
					var missing arrivalShortfall
					var mixed sharedVesselDemand
					if errors.As(err, &mixed) {
						missing = arrivalShortfall{}
						for id, count := range mixed {
							if separated[id] {
								return nil, fmt.Errorf("星球 %d 重建后仍有 %d 座远需塔会占用出口飞船", id, count)
							}
							separated[id] = true
							missing[id] = map[int]arrivalAddition{}
						}
					} else if b.Report.RemoteGroup != 0 && errors.Is(err, errArrivalPeak) && !groupOverloaded {
						groupOverloaded = true
						missing = separateArrivalGroup(&plan)
					} else if errors.As(err, &missing) {
						if !concentrated {
							concentrated = true
							beforeDirect = checkpointFreight(plan, repairs, separated, groupOverloaded)
							changed, e := b.tryDirectSailings(ctx, &plan, missing, planetInput, settle, progress)
							if e != nil {
								return nil, e
							}
							if changed {
								return nil, nil
							}
							beforeDirect = nil
						}
						if e := repairs.advance(b, missing); e != nil {
							return nil, fmt.Errorf("逐塔收货分配未收敛：%w", e)
						}
					}
					if len(missing) != 0 {
						if e := addArrivalCapacity(ctx, &plan, missing, freightWorkers, planetInput, settle, progress); e != nil {
							return nil, e
						}
						return nil, nil
					}
					if progress != nil && ctx.Err() == nil {
						progress(industryplan.Progress{Phase: "packaging", Trace: &industryplan.ProgressTrace{Kind: "freight-rejected", Reason: err.Error()}})
					}
					return nil, fmt.Errorf("逐塔航线核验失败：%w", err)
				}
			}
			if original == nil {
				next, err := b.trySailingRepair(ctx, plan, planetInput, settle, progress)
				if err != nil {
					return nil, err
				}
				if next != nil {
					original = b
					sailingSlots = arrivalRepairs{}
					plan = *next
					return nil, nil
				}
			}
			// 分航程、补仓和联合配平都可能改变中转槽的实收。撤销空置预约必须重做实物和分图。
			if unused := b.freight.unusedArrivalRelays(); len(unused) > 0 {
				if err := retiredArrivals.markRetired(unused); err != nil {
					return nil, err
				}
				return nil, addArrivalCapacity(ctx, &plan, unused, freightWorkers, planetInput, settle, progress)
			}
			if len(retiredArrivals) > 0 || len(directIntakes) > 0 {
				rechecked := map[int64]bool{}
				for k := range retiredArrivals {
					rechecked[k.id] = true
				}
				for id := range directIntakes {
					rechecked[id] = true
				}
				if err := b.checkRebuiltPower(rechecked); err != nil {
					return nil, err
				}
			}
			if beforeTransfers != nil {
				if err := b.checkSailingPower(repairs); err != nil {
					return nil, err
				}
				if err := b.bindIntakes(ctx); err != nil {
					var missing *intakeReceiptError
					if errors.As(err, &missing) && !directIntakes[missing.site] && ctx.Err() == nil {
						directIntakes[missing.site] = true
						if progress != nil {
							progress(industryplan.Progress{Phase: "packaging", PlanetID: missing.site, Trace: &industryplan.ProgressTrace{Kind: "intake-rebuild", Reason: err.Error() + "，仅本星重新核验直收"}})
						}
						return nil, addArrivalCapacity(ctx, &plan, arrivalShortfall{missing.site: {}}, freightWorkers, planetInput, settle, progress)
					}
					return nil, err
				}
			}
			if b.Report.RemoteGroup == 0 {
				if err := b.setStationGroups(ctx, snapshot.FreeRemoteGroups()); err != nil {
					return nil, fmt.Errorf("站组分配核验失败：%w", err)
				}
			}
			if b.Report.Status == "ready" {
				b.Report.Status = "conditional"
			}
		}
		if err := b.checkReceiverSheets(ctx); err != nil {
			return nil, err
		}
		if err := b.checkCompactStartup(beforeCompact, compactSites); err != nil {
			return nil, err
		}
		b.Plan.External, b.Plan.Status = b.Report.External, b.Report.Status
		// 合并、补仓和改派都已结束，趁逐星实物回执尚在，再核对全单连续来源与去向。
		if permitsConstructionExport(req.Planning.DevelopFully, b.Plan) {
			if err := industryplan.CheckContinuousDelivery(req.Planning, b.Plan); err != nil {
				return nil, fmt.Errorf("连续供需核对失败：%w", err)
			}
		}
		if len(b.Report.Warnings) > 0 {
			RecordOperation("diagnostics", "已保存规划诊断", map[string]interface{}{"warnings": b.Report.Warnings})
		}
		b.Report.Warnings, b.Report.Issues = playerMessages(b.Report.Warnings, sites, dataset)
		for i := range b.Report.Planets {
			clean, issues := playerMessages(b.Report.Planets[i].Warnings, sites, dataset)
			b.Report.Planets[i].Warnings = clean
			b.Report.Issues = append(b.Report.Issues, issues...)
		}
		b.Report.Exportable = permitsConstructionExport(req.Planning.DevelopFully, plan) && (b.Report.Status == "ready" || b.Report.Status == "conditional") && len(b.Codes) > 0
		for _, site := range b.Report.Planets {
			b.Report.Exportable = b.Report.Exportable && len(site.Sheets) > 0
		}
		b.localFreight = make(map[int64][]quant.ItemRate)
		for id, actual := range b.Plan.Actuals {
			if len(actual.LocalFreight) > 0 {
				b.localFreight[id] = slices.Clone(actual.LocalFreight)
			}
		}
		b.Plan.Actuals = nil
		stageWarmDevelopment(b)
		return b, nil
	}
	setup := prepareFreight()
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var b *Bundle
		err := setup
		if err == nil {
			b, err = publish()
		}
		if err == nil && b == nil {
			continue
		}
		// 分图后才发现共塔、占仓或同时充电冲突时，依次回退直供和中转。
		// 若仍未通过，最后一次恢复压缩前的整单及其全部收发策略，不让可选布局阻断交付。
		if err != nil && beforeDirect == nil && (beforeTransfers != nil || receiversAdopted || beforeCompact != nil) && ctx.Err() == nil {
			kind, reason := "transfer-fallback", "恢复进料和发货调整前的整单。"
			if beforeTransfers != nil {
				plan, beforeTransfers = beforeTransfers.plan, nil
			} else if receiversAdopted {
				plan, beforeReceivers = beforeReceivers.plan, nil
				receiverTrials, receiversAdopted = false, false
				if allowTransfers {
					beforeTransfers = checkpointFreight(plan, nil, nil, false)
				}
				kind, reason = "receiver-fallback", "恢复行星收货站替换前的工地。"
			} else {
				plan, beforeCompact = beforeCompact.plan, nil
				clear(compactSites)
				clear(compactRepairs)
				receiverTrials, beforeReceivers = false, nil
				if allowTransfers {
					beforeTransfers = checkpointFreight(plan, nil, nil, false)
				}
				kind, reason = "factory-fallback", "恢复制造工区重排前的整单。"
			}
			if progress != nil {
				progress(industryplan.Progress{Phase: "packaging", Trace: &industryplan.ProgressTrace{Kind: kind, Reason: reason + err.Error()}})
			}
			original, sailingSlots = nil, nil
			retiredArrivals = retiredRelays{}
			directIntakes = map[int64]bool{}
			groupOverloaded, concentrated = false, false
			repairs, separated = arrivalRepairs{}, map[int64]bool{}
			publications = make(sheetPublications)
			setup = prepareFreight()
			continue
		}
		if err == nil || beforeDirect == nil || ctx.Err() != nil {
			return b, err
		}
		// 改派后的任意环节失败，回到完整原合同继续补仓。保留已试标记，禁止在两种方案间循环。
		if progress != nil {
			progress(industryplan.Progress{Phase: "packaging", Trace: &industryplan.ProgressTrace{Kind: "sailing-fallback", Reason: "恢复直供改派前的船单和收货进度。" + err.Error()}})
		}
		plan, repairs, separated, groupOverloaded = beforeDirect.plan, beforeDirect.repairs, beforeDirect.separated, beforeDirect.groupOverloaded
		beforeDirect, original, sailingSlots = nil, nil, nil
		retiredArrivals = retiredRelays{}
	}
}

// permitsConstructionExport 普通订单实摆通过即可交付；充分开发还须完成同目标的合并与复核。
func permitsConstructionExport(developFully bool, plan industryplan.Result) bool {
	return plan.Verified && (!developFully || plan.Development != nil && plan.Development.Completed)
}

// sortedCounts 保留可重现的施工材料顺序，供清单与 ZIP 共用。
func sortedCounts[K ~int | ~int16](items map[K]int) []ItemCount {
	result := make([]ItemCount, 0, len(items))
	for id, n := range items {
		result = append(result, ItemCount{ItemID: int(id), Count: n})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ItemID < result[j].ItemID })
	return result
}

// hasWitnessMiner 限制矿区凭证捕获范围为普通与大型固矿采集。
func hasWitnessMiner(mines []industryplan.Mine) bool {
	for _, mine := range mines {
		if mine.FacilityID == 2301 || mine.FacilityID == 2316 {
			return true
		}
	}
	return false
}
