package planet

// 文件职责：在已经选定的星球内试摆多原料制造块；使用：跨星制造装配；边界：保持原分工、整数设备和额定产耗。

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sync"

	"DysonSphereBox/helper/blueprint/build"
	buildcore "DysonSphereBox/helper/blueprint/build/core"
	"DysonSphereBox/helper/blueprint/build/placement"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/industryplan/search"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/transport"
)

// CanCompactManufacturing 先沿用本星已有的工区拆分与带速设置，再核对有无值得重排的制造行。
// 实际派机和落位还可能继续分块，是否接收仍由制造、矿路及逐塔实装决定。
func (in ProductionRequest) CanCompactManufacturing(ctx context.Context) bool {
	if slices.ContainsFunc(in.Plan.Plan.Productions, func(p quant.Production) bool {
		return buildcore.CanRaiseLabStack(p, in.Options.Setting)
	}) {
		return true
	}
	paired, err := combineAdjacentWorks(ctx, in.Plan, in.Options.Setting)
	if err != nil {
		return false
	}
	if in.Plan.SinglePlanet {
		return len(paired.Plan.Productions) < len(in.Plan.Plan.Productions) || buildcore.CompactRowOpportunity(paired.Plan, in.Options.Setting)
	}
	parts, _, err := subdivideWorks(ctx, in.Plan, in.Options.Setting, true, nil)
	if err != nil {
		return false
	}
	if len(paired.Plan.Productions) < len(in.Plan.Plan.Productions) {
		// 相邻合并后仍可能被带宽或工区上限重新拆开，只按实际保留下来的工区估算。
		repacked, _, err := subdivideWorks(ctx, paired, in.Options.Setting, true, nil)
		if err != nil {
			return false
		}
		if len(repacked.Plan.Productions) < len(parts.Plan.Productions) {
			return true
		}
		parts = repacked
	}
	return buildcore.CompactRowOpportunity(parts.Plan, in.Options.Setting)
}

// compactLabWork 让可高叠的多原料研究站先按整块计算列数，避免把一列拆到两个独立工区。
// 每列的带速、分拣器能力和侧向出料仍由模板逐项限制，失败后可恢复原小工区。
func compactLabWork(p quant.Production, setting build.Setting) bool {
	return buildcore.CanRaiseLabStack(p, setting) && p.MachineCount > 8 && p.Capacity != nil && len(p.Inputs) >= 7
}

// subdivideWorks 职责：按带路和同星配送给出的较小机组上限分块。使用：本星制造施工前。边界：父行和流量仍按原合同核对，保留原尺寸后备。
func subdivideWorks(ctx context.Context, site industryplan.PlanetPlan, setting build.Setting, tryNarrowLayout bool, fleet map[int]int) (industryplan.PlanetPlan, []int, error) {
	beltLevel := setting.BeltLv
	beltRate, _ := transport.BeltCapacityPerMinute(beltLevel)
	limitFor := func(p quant.Production) int {
		if p.Capacity == nil {
			return p.MachineCount
		}
		switch {
		case tryNarrowLayout && compactLabWork(p, setting):
			return p.MachineCount
		case len(p.Inputs) >= 7 || p.RecipeID == 58:
			return 8
		case p.RecipeID == 16:
			// 双出料的16台工区若仍要分出高流量的成品带，先以8台将单品出料收敛到一条带。
			if beltRate > 0 && len(p.Capacity.GrossOutputs) > 1 {
				for _, out := range p.Capacity.GrossOutputs {
					if out.RatePerMinute*16 > beltRate*float64(p.MachineCount)+1e-6 {
						return 8
					}
				}
			}
			return 16
		case p.RecipeID == 17 && beltRate > 0:
			// 石墨的重煤入料和成品各需多条带时，窄炉组更容易放入剩余地块。
			if p.Capacity.OutputPerMinute > 3*beltRate {
				for _, feed := range p.Capacity.GrossInputs {
					if feed.RatePerMinute > 5*beltRate {
						return 8
					}
				}
			}
			return p.MachineCount
		case p.RecipeID == 25:
			// 硫酸按三路进料布带；减少单组跨行带路，保留原额定总量。
			return 16
		case tryNarrowLayout && beltLevel == 1 && p.RecipeID == 61 && p.MachineID == 2302 && p.MachineCount == 32:
			// 满尺寸金伯利工区试短带，但主料和成品不增带；两组喷涂仍按实物独立布线。
			for first := 18; first >= 16; first-- {
				fraction := float64(first) / float64(p.MachineCount)
				fits := func(rate quant.ItemRate) bool {
					lanes := func(value float64) float64 { return math.Ceil((value - 1e-6) / beltRate) }
					return lanes(rate.RatePerMinute*fraction)+lanes(rate.RatePerMinute*(1-fraction)) <= lanes(rate.RatePerMinute)
				}
				if !slices.ContainsFunc(p.Capacity.GrossInputs, func(rate quant.ItemRate) bool { return rate.ItemID == 1012 && !fits(rate) }) &&
					!slices.ContainsFunc(p.Capacity.GrossOutputs, func(rate quant.ItemRate) bool { return !fits(rate) }) {
					return first
				}
			}
			return p.MachineCount
		case (tryNarrowLayout && beltLevel == 1 && p.RecipeID == 104 || wideFeedRecipe(p.RecipeID)) && len(p.Capacity.GrossInputs) >= 3 && beltRate > 0:
			// 三路物理进料共需至少七条带，且主料要四条以上时先试窄工区；自用喷涂不能按净流量折掉。
			widest, lanes := 0., 0.
			for _, input := range p.Capacity.GrossInputs {
				widest = max(widest, input.RatePerMinute)
				lanes += math.Ceil(input.RatePerMinute / beltRate)
			}
			if lanes >= 7 && widest > 3*beltRate {
				if widest*16 >= 2*beltRate*float64(p.MachineCount)-1e-6 {
					return 8
				}
				return 16
			}
			return p.MachineCount
		default:
			return p.MachineCount
		}
	}
	if len(fleet) == 0 && !slices.ContainsFunc(site.Plan.Productions, func(p quant.Production) bool { return p.MachineCount > limitFor(p) }) {
		return site, nil, nil
	}
	rows := make([]quant.Production, 0, len(site.Plan.Productions))
	parents := make([]int, 0, len(site.Plan.Productions))
	ids := make([]string, 0, len(site.BlockIDs))
	for i, p := range site.Plan.Productions {
		pieces := []quant.Production{p}
		limit := limitFor(p)
		if size := fleet[i]; size > 0 {
			limit = min(limit, size)
		}
		if p.MachineCount > limit {
			line, err := manufacturingMaterial(ctx, site.Plan, pieces, i)
			if err != nil {
				return site, nil, err
			}
			parts, err := industryplan.SplitProductions(ctx, line, limit)
			if err != nil {
				return site, nil, err
			}
			pieces = parts.Productions
		}
		for part, row := range pieces {
			rows = append(rows, row)
			parents = append(parents, i)
			if i < len(site.BlockIDs) {
				id := site.BlockIDs[i]
				if len(pieces) > 1 {
					id = fmt.Sprintf("%s/工区%d", id, part+1)
				}
				ids = append(ids, id)
			}
		}
	}
	site.Plan.Productions, site.BlockIDs = rows, ids
	graph, err := quant.BuildFlowGraphContext(ctx, site.Plan)
	if err != nil {
		return site, nil, err
	}
	site.Plan.FlowGraph = &graph
	return site, parents, nil
}

// wideFeedRecipe 限定已用实体模板复核的石墨、碳材料和增产剂工序，避免改变其它工序的选址顺序。
func wideFeedRecipe(recipeID int) bool {
	switch recipeID {
	case 17, 31, 33, 107, 108:
		return true
	default:
		return false
	}
}

// isolateNarrowFeedWorks 保住宽带工序的小工区边界，避免首次组合重新合成比原块更难布线的模板。
// 边界：只改变本轮直连分组，规范物料图仍提供真实流量；其它组合与原整块回退不变。
func isolateNarrowFeedWorks(groups directModules, originals, parts []quant.Production, parents []int, fleet map[int]int) {
	for i, neighbors := range groups {
		original := originals[parents[i]]
		if (fleet[parents[i]] == 0 && !wideFeedRecipe(original.RecipeID) && !retryableNarrowRecipe(original.RecipeID)) || parts[i].MachineCount >= original.MachineCount {
			continue
		}
		for neighbor := range neighbors {
			delete(groups[neighbor], i)
		}
		groups[i] = nil
	}
}

// retryableNarrowRecipe 标记后置校验失败时恢复原尺寸的工序。
func retryableNarrowRecipe(recipeID int) bool { return recipeID == 61 || recipeID == 104 }

// moduleSubdivision 职责：保留同一次整星核验中的小工区使用状态和进度上界；使用：几何通过后仍需重试整块时；边界：每次整星核验独立持有。
type moduleSubdivision struct {
	quotedParts *quotedFleetParts // 只在当前一份实装中把超载塔追溯到原工序。
	quotedRetry bool              // 同一布局只补试一次，失败时继续原后备。
	// measured 保存本星实装的带口试拆上限，仅试用一次，不传给扩采或其它星球。
	measured map[int]int
	// avoidFinalPole 保留同一仓杆撞对的失败落点，不对其它模板或星球产生限制。
	avoidFinalPole   *storagePolePlacementFailure
	avoidFinalBelt   *moduleBeltContact
	used, retryWhole bool
	// 整块后备含多份相同工序时先接其中一支。换序后整星仍失败则恢复原搜索。
	probeForks, changedFork bool
	placed, reported        int
	// replayed 记录已采用的制造落位；后续实体校验失败可清除并回到原搜索。
	replayed manufacturingPlacementKey
	// 直连工区复用导致后续失败时，整星按原摆放流程再核验一次。
	usedGroupReplay, retryGroupReplay bool
	// usedFastSite 标记首轮省略或限时试造的组合，失败时恢复同一合同的原候选。
	usedFastSite, retryFastSite bool
	// pendingFast 等待本次整星原版终检，不作为后置校验失败时的共享回执。
	pendingFast *manufacturingPlacement
}

// reportPlaced 职责：累计当前试摆的制造设备；使用：单块落位后；边界：重试整块时只上报超过首轮进度的增量。
func (s *moduleSubdivision) reportPlaced(ctx context.Context, count int) {
	if s == nil {
		industryplan.ReportPlacedMachines(ctx, count)
		return
	}
	s.placed += count
	if s.placed > s.reported {
		industryplan.ReportPlacedMachines(ctx, s.placed-s.reported)
		s.reported = s.placed
	}
}

// subdivisionBands 保留原中心纬区中可试半块的邻区。使用：赤道整块及迁纬均无落点的单星首轮。边界：全纬区原整块后备不受此列表限制。
func subdivisionBands(regions []build.DensityLatitudeOption) []build.DensityLatitudeOption {
	return slices.DeleteFunc(equatorialPlacementRegions(regions, false), func(region build.DensityLatitudeOption) bool { return region.Tier > 3 })
}

// subdivisionTemplate 职责：让半块和同档独立工区共享首个合规形状；使用：按额定合同和实际并发取图；边界：不共享失败、选优图和落点。
func subdivisionTemplate(ctx context.Context, templates *sync.Map, input ProductionRequest, material quant.Result, workers int, region build.DensityLatitudeOption, identity string) (moduleTemplate, bool) {
	if ctx.Err() != nil {
		return moduleTemplate{}, false
	}
	options := input.independentOptions(material)
	options.firstVerifiedLayout = true
	suffix := region.Value + "/" + identity
	key, shared := "subdivided/"+suffix, ""
	if options.settleVerifiedLayout {
		key = "settled/" + key
	} else if !input.Plan.CenterRegionsOnly && !buildcore.CandidateBudgetLimited(ctx) {
		switch {
		case input.Plan.SinglePlanet && region.Value == "equator":
			shared = "single-verified/" + suffix
		case input.Plan.CanRelocate && !input.Plan.SinglePlanet:
			shared = "relocate/" + suffix
		}
	}
	valid := func(template moduleTemplate) bool {
		return template.err == nil && template.generated.SurfacePlan != nil && template.generated.LogisticsSummary != nil
	}
	for _, candidate := range [...]string{key, shared} {
		if candidate == "" {
			continue
		}
		if saved, ok := templates.Load(candidate); ok && valid(saved.(moduleTemplate)) {
			noteTemplateHit(ctx)
			return saved.(moduleTemplate), true
		}
	}
	template := buildSubdivisionTemplateOnce(ctx, templates, key, workers, func() (moduleTemplate, error) {
		return generateIndependentTemplate(ctx, options, material, workers, region, false)
	})
	if ctx.Err() != nil || !valid(template) {
		return moduleTemplate{}, false
	}
	if shared != "" {
		// 独立工区先前的试摆结果仍由它自己的回退流程处理。
		templates.LoadOrStore(shared, template)
	}
	return template, true
}

// buildSubdivisionTemplateOnce 职责：合并多星同档半块的冷生成；使用：只传入未经过协调的纯模板生成器。
// 边界：只在当前任务发布成功形状。先发星的时窗耗尽时，仍有时间的等待星可接手生成。
func buildSubdivisionTemplateOnce(ctx context.Context, templates *sync.Map, key string, workers int, generate func() (moduleTemplate, error)) moduleTemplate {
	task := WithTemplateSession(ctx, nil)
	buildKey := templateBuildKey{key, workers, "subdivided"}
	generateChecked := func() moduleTemplate {
		template, err := generate()
		if ctx.Err() != nil {
			return moduleTemplate{err: ctx.Err()}
		}
		if err != nil {
			return moduleTemplate{err: err}
		}
		if template.generated.SurfacePlan == nil || template.generated.LogisticsSummary == nil {
			return moduleTemplate{err: fmt.Errorf("半块制造模板缺少纬度或物流核验")}
		}
		return template
	}
	// 半块沿用预取的成功发布规则，失败不写入缓存，也不占用独立工区的完整搜索机会。
	template, started := buildTemplateOnce(task, templates, buildKey, key, true, generateChecked)
	if !started && ctx.Err() == nil && (template.err == context.Canceled || template.err == context.DeadlineExceeded) {
		template, _ = buildTemplateOnce(task, templates, buildKey, key, true, generateChecked)
	}
	return template
}

// placeSubdividedModule 职责：在原占用之后试摆两个独立半块；使用：整块低纬试摆失败后；边界：两块都落位才提交，保留整数设备和合同净流，整星仍须复核。
func placeSubdividedModule(ctx context.Context, req *Request, input ProductionRequest, index, workers int, region build.DensityLatitudeOption, catalog *placement.Catalog, templates *sync.Map, boundary *[]build.BoundaryPort, adjacent ...build.DensityLatitudeOption) (obstacleIndex, bool) {
	window := initialTemplateWindow
	if len(adjacent) > 0 {
		window *= 2
	}
	ctx, cancel := search.WithActiveTimeout(ctx, window)
	defer cancel()
	plan := input.Plan.Plan
	production := plan.Productions[index]
	material, err := manufacturingMaterial(ctx, plan, []quant.Production{production}, index)
	if err != nil {
		return obstacleIndex{}, false
	}
	parts, err := industryplan.SplitProductions(ctx, material, (production.MachineCount+1)/2)
	if err != nil {
		return obstacleIndex{}, false
	}

	trial := *req
	trial.manufacturingOccupancy = nil
	var occupied obstacleIndex
	indexed := false
	var scope offAnchorScope
	if jobs, _ := ctx.Value(templateJobsKey{}).(*templateJobs); jobs != nil && !buildcore.CandidateBudgetLimited(ctx) {
		scope = offAnchorScope{proofs: &jobs.offAnchorProofs, snapshot: input.Resources.SHA256, tick: input.Resources.Tick}
	}
	var ports []build.BoundaryPort
	place := func(ctx context.Context, region build.DensityLatitudeOption, part quant.Production, material quant.Result, identity, label string) bool {
		template, ok := subdivisionTemplate(ctx, templates, input, material, workers, region, identity)
		if !ok {
			return false
		}
		if !indexed {
			// 原模板未能生成时不用复制整星占地。两块及后续工区仍按原规则查高架带和地面。
			occupied = manufacturingObstacles(&trial, catalog, input.Plan.MaterialQuote())
			occupied.addElevatedBeltObstacles(trial.Objects, catalog)
			indexed = true
		}
		generated := template.generated
		cursor := &moduleSiteCursor{}
		if occupied.manufacturingPrefix {
			cursor.offAnchor = scope
		}
		objects, err := placeManufacturingTemplate(ctx, trial, template.document, generated.SurfacePlan.AnchorLatitudeGrid, region, label, cursor, occupied, catalog)
		if err != nil || len(objects) == 0 || ctx.Err() != nil {
			return false
		}
		attachManufacturing(&trial, objects, moduleBoundaryPorts(part, generated.LogisticsSummary.ExternalPorts), template.document.GameVersion, &occupied, catalog, &ports)
		return true
	}
	regions := append([]build.DensityLatitudeOption{region}, adjacent...)
	for i, part := range parts.Productions {
		material, err := moduleMaterialPlan(ctx, plan, part, index)
		if err != nil {
			return obstacleIndex{}, false
		}
		identity, err := independentTemplateIdentity(material, input.independentOptions(material).manufacturingSettings(), workers)
		if err != nil {
			return obstacleIndex{}, false
		}
		label := fmt.Sprintf("制造模块 %d/工区%d", index+1, i+1)
		placed := false
		for _, target := range regions {
			if ctx.Err() != nil {
				return obstacleIndex{}, false
			}
			attempt, stop := ctx, func() {}
			if len(adjacent) > 0 {
				// 单个冷纬区不能吃掉全部切块时窗。当前半块提交后，下一半按相同纬区顺序避让。
				attempt, stop = search.WithActiveTimeout(ctx, 2*initialTemplateWindow/3)
			}
			placed = place(attempt, target, part, material, identity, label)
			stop()
			if placed {
				break
			}
		}
		if !placed {
			return obstacleIndex{}, false
		}
	}
	if ctx.Err() != nil {
		return obstacleIndex{}, false
	}
	req.Objects, req.GameVersion = trial.Objects, trial.GameVersion
	*boundary = append(*boundary, ports...)
	return occupied, true
}
