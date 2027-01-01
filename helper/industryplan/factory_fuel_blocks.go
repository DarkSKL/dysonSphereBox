package industryplan

// 文件职责：限定普通多星燃料闭环的额定分块试排；使用：单星筛选后首次跨星报价。
// 边界：额定试排须通过原施工复核，无法交付时从比例分块继续，不改变请求设置。

import (
	"context"
	"slices"

	"DysonSphereBox/helper/quant"
)

// canTryRatedFuelFactoryBlocks 职责：筛选已采用大单实物批预检的普通低算力建设单；使用：排除单星后；边界：副产物和开发候选沿用原切块规则。
func canTryRatedFuelFactoryBlocks(ctx context.Context, req Request, world World, validate Validator) bool {
	return validate != nil && world.CheckSourceSites != nil && BatchSourceSurvey(ctx) &&
		req.Profile == "low" && req.Preference == "construction" && req.Mining.MaximizeOutput &&
		!req.DevelopFully && !req.retainDevelopmentSeed && len(req.ByproductProductIDs) == 0 && req.byproductTrial == nil &&
		enabled(req.EnableMining, true) && enabled(req.EnableLogistics, true) &&
		req.EnablePower && req.EnableFuel && (req.Energy.Default.Mode == "auto" || req.Energy.Default.Mode == "fixed")
}

// hasManufacturedPowerFuel 职责：确认跨星报价中存在内制发电燃料；使用：只推进行为相关的额定分块候选；边界：不把透镜接收辅助量、玩家外供或直接采煤当制造。
func hasManufacturedPowerFuel(book Result) bool {
	if len(book.Planets) < 2 || len(book.Plan.Productions) == 0 {
		return false
	}
	for _, need := range book.EnergyNeeds {
		if !significant(need.RatePerMinute) || slices.Contains(book.Plan.ExternalInputItemIDs, need.ItemID) ||
			slices.ContainsFunc(book.Plan.RawInputs, func(raw quant.ItemRate) bool { return raw.ItemID == need.ItemID && significant(raw.RatePerMinute) }) {
			continue
		}
		if !slices.ContainsFunc(book.Planets, func(site PlanetPlan) bool {
			return site.Power != nil && slices.ContainsFunc(site.Power.Sources, func(source PowerSource) bool {
				return source.FuelItemID == need.ItemID && significant(source.FuelRatePerMinute)
			})
		}) {
			continue
		}
		if slices.ContainsFunc(book.Plan.Productions, func(row quant.Production) bool {
			return slices.ContainsFunc(row.Outputs, func(out quant.ItemRate) bool {
				return out.ItemID == need.ItemID && significant(out.RatePerMinute)
			})
		}) {
			return true
		}
	}
	return false
}

// withRatedFuelFactoryFallback 职责：管理一次额定试排与原比例后备；使用：实际切到额定时由 plan 标记；边界：未切换不重跑，父任务停止后不试后备。
func withRatedFuelFactoryFallback(ctx context.Context, progress func(Progress), plan func(ratedAttempt *bool) (Result, error)) (Result, error) {
	started := false
	book, err := plan(&started)
	if !started {
		return book, err
	}
	if canceled := ctx.Err(); canceled != nil {
		return Result{}, canceled
	}
	if err == nil && book.Verified && (book.Status == "ready" || book.Status == "conditional") && hasManufacturedPowerFuel(book) {
		return book, nil
	}
	if progress != nil {
		progress(Progress{Trace: &ProgressTrace{Kind: "factory-rated-fuel-fallback"}})
	}
	return plan(nil)
}
