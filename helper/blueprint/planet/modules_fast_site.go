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

// fastSiteFirstPass 职责：减少可迁星工地的陌生大组合；使用：供电可覆盖的多星首轮；边界：低算力仍用单槽，原组和原工地复核保留完整后备。
func fastSiteFirstPass(input ProductionRequest, direct directModules, workers int, powerFloor float64, budgetLimited bool) bool {
	trial := input.Options.subdivision
	// 整个工地已经超过一次直连组合的 128 台上限，并且分工器保留原星复查时，
	// 先用已有模板和少量双工序试摆。单槽小工地只有真实三行直连也值得跳过冷大组。
	size := input.Plan.Plan.MachineCount
	quick := size >= fastSiteMinMachines || input.Plan.DeferFactoryFallback && (size > directModuleMachines ||
		workers == 1 && slices.ContainsFunc(direct, func(neighbors map[int]float64) bool { return len(neighbors) >= 2 }))
	return input.Plan.CanRelocate && !input.Plan.SinglePlanet && workers > 0 &&
		quick && powerFloor == 0 && !budgetLimited &&
		trial != nil && !trial.retryFastSite && !trial.retryWhole && !trial.retryGroupReplay
}

// pairFirstSitePass 仅在可恢复的多星合同首轮试摆并列工序，完整重试仍按原组合顺序。
func pairFirstSitePass(input ProductionRequest, workers int, powerBlocked bool) bool {
	trial := input.Options.subdivision
	return !powerBlocked && workers >= 2 && !input.Plan.SinglePlanet && input.Plan.CanRelocate &&
		input.Plan.DeferFactoryFallback && trial != nil && !trial.retryFastSite && !trial.retryWhole && !trial.retryGroupReplay
}

// singleVerifiedSitePass 职责：限定单星首个终检模板的试摆档；使用：标准单星制造首轮；边界：不改组序，限额及整星后备沿用原档。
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
		x, y := rows[a], rows[b]
		return x.RecipeID == y.RecipeID && x.MachineID == y.MachineID && x.MachineCount == y.MachineCount &&
			x.ProliferatorMode == y.ProliferatorMode && x.IncreasePoints == y.IncreasePoints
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
		id, err := independentTemplateIdentity(material, input.Options.Setting, workers)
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
