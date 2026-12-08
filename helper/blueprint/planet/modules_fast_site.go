package planet

// 文件职责：为可迁星大型工地限定首次试摆的陌生组合；边界：原整星搜索仍可在快速布局验收失败后返回。

import (
	"context"
	"errors"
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
)

// fastSiteFirstPass 只在供电可覆盖且未进入原候选恢复的多星标准工地启用。
func fastSiteFirstPass(input ProductionRequest, workers int, powerFloor float64, budgetLimited bool) bool {
	trial := input.Options.subdivision
	// 整个工地已经超过一次直连组合的 128 台上限，并且分工器保留原星复查时，
	// 先用已有模板和少量双工序试摆，避免相邻星同时为同一超宽工序反复求全组合。
	size := input.Plan.Plan.MachineCount
	quick := size >= fastSiteMinMachines || input.Plan.DeferFactoryFallback && size > directModuleMachines
	return input.Plan.CanRelocate && !input.Plan.SinglePlanet && workers >= 2 &&
		quick && powerFloor == 0 && !budgetLimited &&
		trial != nil && !trial.retryFastSite && !trial.retryWhole && !trial.retryGroupReplay
}

// pairFirstSitePass 仅在可恢复的多星合同首轮试摆并列工序，完整重试仍按原组合顺序。
func pairFirstSitePass(input ProductionRequest, workers int, powerBlocked bool) bool {
	trial := input.Options.subdivision
	return !powerBlocked && workers >= 2 && !input.Plan.SinglePlanet && input.Plan.CanRelocate &&
		input.Plan.DeferFactoryFallback && trial != nil && !trial.retryFastSite && !trial.retryWhole && !trial.retryGroupReplay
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
	if err != nil || key == "" {
		return false
	}
	if template, ok := cache.Load(key); ok && template.(moduleTemplate).err == nil {
		return true
	}
	if session, ok := ctx.Value(templateSessionKey{}).(*TemplateSession); ok {
		_, found := session.load(templateBuildKey{key, workers, "direct"})
		return found
	}
	return false
}
