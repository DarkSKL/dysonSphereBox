package planet

// 文件职责：限定首次直连的试摆方式；使用：整星制造选址；边界：快试失败后保留原整星搜索。

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"DysonSphereBox/helper/blueprint/build"
	"DysonSphereBox/helper/quant"
)

var errFastSitePairWindow = errors.New("直连快试时窗已耗尽")

// buildFastDirectTemplateOnce 只在任务内复用快试失败；完整搜索仍可生成同一形状。
func buildFastDirectTemplateOnce(ctx context.Context, templates *sync.Map, key string, workers int, generate func() moduleTemplate) (moduleTemplate, bool) {
	quick := templateBuildKey{"fast-site/" + key, workers, "direct-fast"}
	return buildTemplateOnce(ctx, templates, quick, key, false, func() moduleTemplate {
		template := generate()
		// 只有正常快试确实用尽自己的时窗才记账；继承的父级中断不保留。
		if template.err != nil && context.Cause(ctx) == errFastSitePairWindow {
			templates.Store(quick.shape, template)
		}
		return template
	})
}

const (
	fastSiteMinMachines = 500
	fastSiteColdPairs   = 2
	fastSitePairWindow  = 4 * time.Second
	// singleVerifiedBlockWindow 只限额外的单星冷独立块试摆，不缩短失败后本纬区的原时窗。
	singleVerifiedBlockWindow = 8 * time.Second
)

// retryTailPair 判断跨过中间工区的末段直连是否值得用完整时窗再试一次。
// 同规格尾行扩成多块后，首块仍可沿用原来的进料方式。只补试限时退件，
// 每一块仍按当次实物流量独立生成和落位，不能用第一块的成功代替其余块的验收。
func retryTailPair(ctx, quick context.Context, group []int, rows []quant.Production, cause error) bool {
	if len(group) != 2 || group[0] < 0 || group[0] >= len(rows) || group[1] <= group[0]+1 || group[1] >= len(rows) || ctx.Err() != nil {
		return false
	}
	if end := group[1]; end < len(rows)-1 {
		x := rows[end]
		if x.RecipeID <= 0 || x.MachineCount <= 0 || quant.SameProductionSpec(x, rows[end-1]) {
			return false
		}
		for _, y := range rows[end+1:] {
			if !quant.SameProductionSpec(x, y) {
				return false
			}
		}
	}
	if cause != nil {
		return templateTimedOut(cause) || errors.Is(cause, context.DeadlineExceeded)
	}
	return context.Cause(quick) == errFastSitePairWindow
}

// reuseDirectOnRepair 在可迁移工地的同星复核中优先使用现成的直连图和独立工区。
// 使用：同星首轮已经试过直连，后续仍可恢复原模板。边界：单星、原档重试、预算模式保持原搜索。
func reuseDirectOnRepair(input ProductionRequest, limited bool) bool {
	trial := input.Options.subdivision
	return trial != nil && trial.retryFastSite && input.Plan.CanRelocate && input.Plan.DeferFactoryFallback &&
		!input.Plan.SinglePlanet && !input.Plan.RetryFactoryTemplates && !limited &&
		(input.Plan.Plan.MachineCount > directModuleMachines || len(input.Plan.Plan.Productions) >= 3 && dispatchesLocalFreight(input))
}

// dispatchesLocalFreight 跨星出货可能新增无人机中继，机位调整后整组精确流量也会改变。
func dispatchesLocalFreight(input ProductionRequest) bool {
	return len(input.Plan.OutboundFleet) > 0 && input.Options.DroneCargo > 0 && input.Options.DroneSpeed > 0
}

// fastSiteFirstPass 职责：减少可迁星工地的陌生大组合；使用：供电可覆盖的多星首轮；边界：低算力仍用单槽，原组和原工地复核保留完整后备。
func fastSiteFirstPass(input ProductionRequest, direct directModules, workers int, powerFloor float64, budgetLimited bool) bool {
	trial := input.Options.subdivision
	// 整个工地已经超过一次直连组合的 128 台上限，并且分工器保留原星复查时，
	// 先用已有模板和少量双工序试摆。单槽或需要配船的小工地只在存在三行直连时提前试摆。
	size := input.Plan.Plan.MachineCount
	quick := size >= fastSiteMinMachines || input.Plan.DeferFactoryFallback && (size > directModuleMachines ||
		(workers == 1 || dispatchesLocalFreight(input)) && slices.ContainsFunc(direct, func(neighbors map[int]float64) bool { return len(neighbors) >= 2 }))
	// 固定分工压缩时有已验工地兜底，同样先用已验直连和独立模板，避免对每个原组冷排。
	return (input.Plan.CanRelocate || input.Options.CompactMachineRows) && !input.Plan.SinglePlanet && workers > 0 &&
		quick && powerFloor == 0 && !budgetLimited &&
		trial != nil && !trial.retryFastSite && !trial.retryWhole && !trial.retryGroupReplay
}

// pairFirstSitePass 仅在可恢复的多星合同首轮试摆并列工序，完整重试仍按原组合顺序。
func pairFirstSitePass(input ProductionRequest, workers int, powerBlocked bool) bool {
	trial := input.Options.subdivision
	return !powerBlocked && workers >= 2 && !input.Plan.SinglePlanet && input.Plan.CanRelocate &&
		input.Plan.DeferFactoryFallback && trial != nil && !trial.retryFastSite && !trial.retryWhole && !trial.retryGroupReplay
}

// singleVerifiedSitePass 职责：限定单星首个终检模板的试摆档；使用：标准单星制造首轮；边界：限额及整星后备沿用原档。
func singleVerifiedSitePass(input ProductionRequest, workers int, budgetLimited bool) bool {
	trial := input.Options.subdivision
	return input.Plan.SinglePlanet && !input.Plan.CenterRegionsOnly && workers >= 2 && !budgetLimited &&
		trial != nil && !trial.retryFastSite && !trial.retryWhole && !trial.retryGroupReplay
}

// preferSiblingPair 先连接同分支的一个副本；只有三行组成分叉、后两行是等规模同设备工序时才交换顺序。
func preferSiblingPair(adjacent directModules, groups [][]int, rows []quant.Production) bool {
	if len(groups) != 2 || len(groups[0]) != 3 || len(groups[1]) != 2 {
		return false
	}
	full, pair := groups[0], groups[1]
	for _, hub := range pair {
		if len(adjacent[hub]) < 2 {
			continue
		}
		var branches [2]int
		n := 0
		for _, branch := range full {
			if branch != hub {
				branches[n] = branch
				n++
			}
		}
		a, b := branches[0], branches[1]
		if adjacent[hub][a] <= 0 || adjacent[hub][b] <= 0 || adjacent[a][b] != 0 {
			continue
		}
		return sameBranch(rows[a], rows[b])
	}
	return false
}

// sameBranch 核对并列工序的配方、设备规模和增产设置，不按物品或星球分类。
func sameBranch(x, y quant.Production) bool {
	return x.RecipeID == y.RecipeID && x.MachineID == y.MachineID && x.MachineCount == y.MachineCount &&
		x.ProliferatorMode == y.ProliferatorMode && x.IncreasePoints == y.IncreasePoints
}

// preferForkPair 职责：在有多个并列副本的大组中先接相邻的两行，减少多端口同时装箱的冲突。
// 使用：仅在实测机位退件之后的整块复核中，双行能接到一支且大组没有已验图时换序。
// 边界：不删减大组。采用双行的整星仍退件时，再按原组合顺序复核同一分工。
func preferForkPair(ctx context.Context, input ProductionRequest, adjacent directModules, groups [][]int, workers int, region build.DensityLatitudeOption, cache *sync.Map) bool {
	trial := input.Options.subdivision
	if trial == nil || !trial.probeForks || !trial.retryWhole || len(groups) != 2 || len(groups[0]) < 4 || len(groups[1]) != 2 {
		return false
	}
	full, pair := groups[0], groups[1]
	rows := input.Plan.Plan.Productions
	for _, a := range pair {
		for _, b := range full {
			if a == b || adjacent[a][b] != 0 || !sameBranch(rows[a], rows[b]) {
				continue
			}
			for _, hub := range full {
				if adjacent[hub][a] > 0 && adjacent[hub][b] > 0 {
					return !hasFastSiteDirectTemplate(ctx, input, full, workers, region, cache)
				}
			}
		}
	}
	return false
}

// hasFastSiteDirectTemplate 只认可精确当前合同的成功纯形状；星面及物流仍由原入口重验。
func hasFastSiteDirectTemplate(ctx context.Context, input ProductionRequest, group []int, workers int, region build.DensityLatitudeOption, cache *sync.Map) bool {
	_, key, err := directTemplateInput(ctx, input, group, workers, region)
	return err == nil && key != "" && hasVerifiedTemplate(ctx, cache, templateBuildKey{key, workers, "direct"})
}

// independentPairAvailable 按独立工区的额定输入和选区检查本任务缓存。任一行缺图、失败或设备档位不同，均保留冷直连机会。
func independentPairAvailable(ctx context.Context, templates *sync.Map, input ProductionRequest, group []int, workers int, region build.DensityLatitudeOption) bool {
	for _, i := range group {
		row := input.Plan.Plan.Productions[i]
		material, err := moduleMaterialPlan(ctx, input.Plan.Plan, row, i)
		if err != nil {
			return false
		}
		id, err := independentTemplateIdentity(material, input.independentOptions(material).manufacturingSettings(), workers)
		if err != nil {
			return false
		}
		key := region.Value + "/" + id
		saved, found := templates.Load(key)
		if !found {
			saved, found = templates.Load("relocate/" + key)
		}
		if !found || saved.(moduleTemplate).err != nil {
			return false
		}
	}
	return true
}

// repeatedPair 判断当前双行之外是否还有两条未摆放的同配置工序也有直接物料流。
// 只影响试排先后，公用一个端口的扇入或扇出不能当作两对独立直连。
func (adjacent directModules) repeatedPair(group []int, placed []bool, rows []quant.Production) bool {
	if len(group) != 2 || len(placed) != len(rows) || len(adjacent) != len(rows) {
		return false
	}
	a, b := group[0], group[1]
	for i, neighbors := range adjacent {
		if i == a || i == b || placed[i] || !sameBranch(rows[i], rows[a]) {
			continue
		}
		for j, flow := range neighbors {
			if flow > 0 && j != a && j != b && j != i && !placed[j] && sameBranch(rows[j], rows[b]) {
				return true
			}
		}
	}
	return false
}

// hasVerifiedTemplate 职责：确认原候选有已通过的纯形状；使用：在额外快试前优先原图；边界：命中仍须真实落位。
func hasVerifiedTemplate(ctx context.Context, cache *sync.Map, key templateBuildKey) bool {
	if template, ok := cache.Load(key.shape); ok && template.(moduleTemplate).err == nil {
		return true
	}
	if session, ok := ctx.Value(templateSessionKey{}).(*TemplateSession); ok {
		_, found := session.load(key)
		return found
	}
	return false
}

// sharedPartialPair 判断双行直连是否仍需向并列工序分货，或由其它工区补足。
// 使用：同规格工区间有余量分流，或联产工区还须给下游补料时，优先独立摆放。
// 边界：只安排首轮顺序，手动来料、完整大组和非正流量不参与。
func sharedPartialPair(rows []quant.Production, group []int, limits map[int]*localCargoLimit) bool {
	if len(group) != 2 || len(limits) == 0 {
		return false
	}
	repeated := func(k int) bool {
		for j := range rows {
			if j != k && sameBranch(rows[j], rows[k]) {
				return true
			}
		}
		return false
	}
	for i, index := range group {
		row, peer := rows[index], group[1-i]
		for _, out := range row.Outputs {
			v := limits[out.ItemID]
			if v == nil || v.manual || out.RatePerMinute <= 0 {
				continue
			}
			needsSupply := false
			for _, in := range rows[peer].Inputs {
				if in.ItemID != out.ItemID || in.RatePerMinute <= 0 {
					continue
				}
				give, take := out.RatePerMinute, in.RatePerMinute
				eps := quant.FlowTolerance(give, take)
				if give > take+eps && repeated(index) && repeated(peer) {
					return true
				}
				needsSupply = needsSupply || take > give+eps
			}
			if !needsSupply {
				continue
			}
			for _, other := range row.Outputs {
				limit := limits[other.ItemID]
				if other.ItemID != out.ItemID && other.RatePerMinute > 0 && limit != nil && !limit.manual && limit.used > 0 {
					return true
				}
			}
		}
	}
	return false
}

// parallelCoProductFeed 判断并列联产行能否共同供给一条单原料工序。
// 使用：单行供不齐、下游仍要收货且上游仍有其它产物要送出时，首轮优先独立带口。
// 边界：只推迟尚无实物的双行直连。多料工序可能借其它分支减少塔位，保留其原搜索次序。
func parallelCoProductFeed(rows []quant.Production, group []int, limits map[int]*localCargoLimit) bool {
	if len(group) != 2 || len(limits) == 0 {
		return false
	}
	for i, index := range group {
		source, peer := rows[index], rows[group[1-i]]
		if len(source.Outputs) < 2 || len(peer.Inputs) != 1 {
			continue
		}
		feed := peer.Inputs[0]
		v := limits[feed.ItemID]
		need := feed.RatePerMinute
		if v == nil || v.manual || need <= 0 || v.used > need+quant.FlowTolerance(v.used, need) {
			continue
		}
		var give float64
		coProduct := false
		for _, out := range source.Outputs {
			if out.ItemID == feed.ItemID {
				give += out.RatePerMinute
			} else if out.RatePerMinute > 0 {
				coProduct = true
			}
		}
		if !coProduct || give <= 0 || give >= need-quant.FlowTolerance(give, need) {
			continue
		}
		covered := give
		for j, row := range rows {
			if j == index || j == group[1-i] || !sameBranch(source, row) {
				continue
			}
			for _, out := range row.Outputs {
				if out.ItemID == feed.ItemID && out.RatePerMinute > 0 {
					covered += out.RatePerMinute
				}
			}
			if covered >= need-quant.FlowTolerance(covered, need) {
				return true
			}
		}
	}
	return false
}
