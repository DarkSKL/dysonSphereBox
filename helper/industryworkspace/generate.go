package industryworkspace

// 文件职责：把固定存档与量化求解、逐星几何、最终产能复核连接起来，不在前端重算。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"runtime"
	"sort"
	"sync"

	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/layoutgpu"
	"DysonSphereBox/helper/blueprint/planet"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

// verifiedConstruction 将可粘贴的施工次序与对应星球的核验结果一并保留。
type verifiedConstruction struct {
	layout planet.ProductionResult
	parts  []ConstructionPart
	// witness 与原图一起保存经过完整验证的矿机接驳，可传给下一档。
	witness *planet.MiningWitness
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

// Generate 编排一次完整计算。布局回传的实物证据和蓝图由同一候选携带，只发布最终获选版本。
func Generate(ctx context.Context, req Request, selection Selection, world industryplan.World, snapshot *saveanalysis.Snapshot, progress func(industryplan.Progress)) (*Bundle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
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
			MaximizeMiningOutput: req.Planning.Mining.MaximizeOutput && (req.Planning.EnableMining == nil || *req.Planning.EnableMining),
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
	type sourceReceiptKey struct {
		contract string
		witness  *planet.MiningWitness
	}
	// 只有勾选充分开发与最大化矿机的订单允许留存和尝试上档已核验实体。
	miningWitnesses := req.Planning.DevelopFully && req.Planning.Mining.MaximizeOutput
	witnessFor := func(ctx context.Context, id int64) *planet.MiningWitness {
		if miningWitnesses {
			if prior, ok := industryplan.ExpansionMiningArtifact(ctx, id).(*verifiedConstruction); ok && prior != nil {
				return prior.witness
			}
		}
		return nil
	}
	var checkedSources sync.Map
	var miningFailures sourceFailureCache
	world.CheckSourceSites = func(ctx context.Context, p industryplan.PlanetPlan) error {
		if len(p.Mines) == 0 && p.Photons == nil {
			return (planet.SourceLoad{}).CheckManufacturingPower(p, req.Options.InserterLevel)
		}
		contract, err := sourceSiteKey(p)
		if err != nil {
			return err
		}
		witness := witnessFor(ctx, p.PlanetID)
		key := sourceReceiptKey{contract: contract, witness: witness}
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
	buildSite := func(ctx context.Context, input planet.ProductionRequest) (industryplan.PlanetActual, error) {
		p := input.Plan
		var err error
		var verified verifiedConstruction
		var key constructionKey
		var cacheable, reused bool
		witness := witnessFor(ctx, p.PlanetID)
		needsWitness := miningWitnesses && hasWitnessMiner(p.Mines)
		if witness == nil && construction != nil && !buildcore.CandidateBudgetLimited(ctx) {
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
		actual := built.Actual
		if req.Planning.DevelopFully && input.Options.MaximizeMiningOutput {
			actual.ConnectedMining = make(map[int]float64)
			for _, mine := range built.Mining {
				if mine.ReserveStorage == 0 && (mine.FacilityID == 2301 || mine.FacilityID == 2316) {
					actual.ConnectedMining[mine.ItemID] += mine.RatePerMinute
				}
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
			if cacheable && industryplan.CheckSiteWitness(p, built.Actual) == nil {
				construction.remember(ctx, key, verified)
			}
		}
		actual.Artifact = &verified
		return actual, nil
	}
	validator := func(ctx context.Context, p industryplan.PlanetPlan) (industryplan.PlanetActual, error) {
		input, err := planetInput(ctx, p)
		if err != nil {
			return industryplan.PlanetActual{}, err
		}
		input.Options.RequiredMiningOnly = req.Planning.DevelopFully && input.Options.MaximizeMiningOutput
		return buildSite(ctx, input)
	}
	ctx, stageWarmDevelopment := construction.withWarmDevelopment(ctx, req, selection)
	plan, err := industryplan.Plan(ctx, req.Planning, world, validator, progress)
	if err != nil {
		return nil, err
	}
	// 只给最终保留的工地补矿，避免每档副产物报价、补电和撤站试排都扫描整星。
	developResources := req.Planning.DevelopFully && (req.Planning.EnableMining == nil || *req.Planning.EnableMining)
	if developResources && permitsConstructionExport(true, plan) {
		settings := req.Planning.Mining
		if settings.SpeedMultiplier == 0 {
			settings.SpeedMultiplier = req.Planning.Quant.Settings.MiningSpeedMultiple
		}
		if settings.FacilityID == 2316 && settings.FacilityMultiplier == 0 {
			settings.FacilityMultiplier = req.Planning.Quant.Settings.MiningEfficiencyLarge
		}
		clock := search.ActiveTimer(ctx)
		for i, p := range plan.Planets {
			if err := search.Checkpoint(ctx); err != nil {
				return nil, err
			}
			prior := plan.Actuals[p.PlanetID]
			base, ok := prior.Artifact.(*verifiedConstruction)
			if !ok || base == nil || sites[p.PlanetID].Gas {
				continue
			}
			input, err := planetInput(ctx, p)
			if err != nil {
				return nil, err
			}
			if !needsResourceDevelopment(input, base.layout) {
				continue
			}
			if progress != nil {
				progress(industryplan.Progress{Phase: "develop-resources", PlanetID: p.PlanetID, Completed: i, Total: len(plan.Planets)})
			}
			input.Options.DevelopResources = &settings
			start := clock()
			next, err := buildSite(ctx, input)
			metrics.Rebuilds++
			metrics.RebuildMillis += (clock() - start).Milliseconds()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			plan.Actuals[p.PlanetID] = verifiedResourceDevelopment(p, prior, next, err)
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
	manualRoutes := len(plan.Planets) > 0 && plan.Planets[0].ManualRoutes
	for _, route := range b.Report.Routes {
		if route.VesselLoad <= 0 {
			continue
		}
		if remoteGroup != 0 && !manualRoutes {
			b.Report.RemoteGroup = bits.TrailingZeros64(remoteGroup) + 1
		} else {
			reason := "没有可确认的空闲物流站组。"
			if manualRoutes {
				reason = "同一物品有多个发送和接收地点，共组会允许计划外配对。"
			}
			b.Report.Warnings = append(b.Report.Warnings, reason+"新塔已设为指定航线，请在粘贴后按运输清单建立站对站航线。")
			if b.Report.Status == "ready" {
				b.Report.Status = "conditional"
			}
		}
		break
	}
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
				return nil, fmt.Errorf("星球 %d 的已核验布局缺少蓝图", p.PlanetID)
			}
			result := &verified.layout
			sheet.Longitude, sheet.Latitude, sheet.Direction = result.Anchor.Longitude*180/math.Pi, result.Anchor.Latitude*180/math.Pi, result.Direction
			sheet.Buildings, sheet.Areas, sheet.FoundationCells = result.BuildingCount, result.AreaCount, result.FoundationCells
			sheet.SoilEstimateKnown, sheet.SoilLowerBound, sheet.SoilUpperBound = result.SoilEstimateKnown, result.SoilLowerBound, result.SoilUpperBound
			sheet.Warnings, sheet.Ports = actual.Warnings, actual.Ports
			sheet.Stations, sheet.Power = result.StationCount, actual.Power
			if result.RequiredGridMW > 0 {
				b.recordRequiredGrid(p.PlanetID, result.RequiredGridMW)
			}
			sheet.Fleet = actual.Fleet
			sheet.Materials = sortedCounts(result.ItemCounts)
			sheet.ExistingSlots = existingSlots(snapshot, p.PlanetID, result.LocalModes, p.Ports)
			if len(sheet.ExistingSlots) > 0 && b.Report.Status == "ready" {
				b.Report.Status = "conditional"
			}
			sheet.StationStorage = sortedCounts(result.StationStorage)
			for _, item := range result.LocalDroneItems {
				b.Report.External = append(b.Report.External, industryplan.External{PlanetID: p.PlanetID, ItemID: item, Kind: "local-drones"})
				if b.Report.Status == "ready" {
					b.Report.Status = "conditional"
				}
			}
			installed := map[int]int{}
			connectedRate := map[int]float64{}
			coveredItems := map[int]int64{}
			for _, mine := range result.Mining {
				sheet.MinePlacements = append(sheet.MinePlacements, MinePlacement{
					ItemID: mine.ItemID, FacilityID: mine.FacilityID, BuildingIndex: mine.BuildingIndex, VeinIDs: mine.VeinIDs, CoveredItems: mine.CoveredItems, ReserveStorage: mine.ReserveStorage,
					Longitude: mine.Position.Longitude * 180 / math.Pi, Latitude: mine.Position.Latitude * 180 / math.Pi, RatePerMinute: mine.RatePerMinute,
				})
				if mine.ReserveStorage > 0 {
					continue
				}
				installed[mine.ItemID]++
				if req.Planning.Mining.MaximizeOutput && (mine.FacilityID == 2301 || mine.FacilityID == 2316) {
					connectedRate[mine.ItemID] += mine.RatePerMinute
				}
				if mine.CoveredItems != nil {
					coveredItems[mine.ItemID] += mine.NewCoveredItems
				}
			}
			for i, mine := range sheet.Mines {
				sheet.Mines[i].ConnectedCapacityPerMinute = connectedRate[mine.ItemID]
				if n, ok := installed[mine.ItemID]; ok {
					sheet.Mines[i].Count = n
				}
				if count, ok := coveredItems[mine.ItemID]; ok && mine.RatePerMinute > 0 {
					minutes := float64(count) / mine.RatePerMinute
					sheet.Mines[i].CoveredItems, sheet.Mines[i].AvailableMinutes = &count, &minutes
				}
			}
			if developResources && !site.Gas {
				detail, err := snapshot.PlanningPlanetDetail(ctx, p.PlanetID)
				if err != nil {
					return nil, err
				}
				sheet.Resources = resourceDevelopment(detail, result.Mining)
			}
			b.Plan.Planets[index].Mines = sheet.Mines
			if err := b.addSheets(ctx, &sheet, verified.parts); err != nil {
				return nil, err
			}
		}
		b.Report.Planets = append(b.Report.Planets, sheet)
	}
	b.annotateOrbitalSupply(world, sites, dataset)
	b.Plan.External, b.Plan.Status = b.Report.External, b.Report.Status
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
	b.Plan.Actuals = nil
	stageWarmDevelopment(b)
	return b, nil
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
