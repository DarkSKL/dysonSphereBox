package planet

// 文件职责：为可迁星大型工地限定首次试摆的陌生组合；边界：原整星搜索仍可在快速布局验收失败后返回。

import (
	"context"
	"sync"
	"time"

	"DysonSphereBox/helper/blueprint/build"
)

const (
	fastSiteMinMachines = 500
	fastSiteColdPairs   = 2
	fastSitePairWindow  = 4 * time.Second
)

// fastSiteFirstPass 只在供电可覆盖且未进入原候选恢复的多星标准工地启用。
func fastSiteFirstPass(input ProductionRequest, workers int, powerFloor float64, budgetLimited bool) bool {
	trial := input.Options.subdivision
	return input.Plan.CanRelocate && !input.Plan.SinglePlanet && workers >= 2 &&
		input.Plan.Plan.MachineCount >= fastSiteMinMachines && powerFloor == 0 && !budgetLimited &&
		trial != nil && !trial.retryFastSite && !trial.retryWhole && !trial.retryGroupReplay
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
