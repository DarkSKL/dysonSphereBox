package industryplan

// 文件职责：保留自动供电的逐电源淘汰条件，生成需要补勘的原料需求。
// 使用：仅在本星所有允许的电源均失败时汇总。边界：补勘不代表采矿、燃料或供电已经通过验收。

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/helper/quant"
)

const autoPowerUnavailable = "自动供电未找到可行方案"

// fuelConflictRetry 只在常规分工全部落选且确有直燃用量时重排。使用原请求重开一轮，
// 不继承失败时调查的星域或辅助目标。已指定的电源、交付目标、外供和设备配置均保留。
func fuelConflictRetry(ctx context.Context, submitted, req Request, world World, primary quant.Result, rejected Result) (Request, bool, bool) {
	if !req.EnablePower || !req.EnableFuel || req.conserveFuelRaw != 0 || req.byproductTrial != nil ||
		rejected.Status != "infeasible" || len(rejected.fuelSurvey) == 0 || len(req.Energy.AllowedFacilityIDs) == 1 ||
		len(rejected.Plan.ByproductTargets) > 0 || len(rejected.Plan.Targets) <= len(req.Quant.Targets) {
		return submitted, false, false
	}
	// 燃料量化器把本轮自用目标附在玩家订单后面。主单直接交付的原料不能当成电厂耗料。
	self := rejected.Plan.Targets[len(req.Quant.Targets):]
	for _, gap := range rejected.fuelSurvey {
		if slices.ContainsFunc(self, func(t quant.Target) bool {
			return t.ItemID == gap.ItemID && significant(t.RatePerMinute)
		}) {
			submitted.conserveFuelRaw = gap.ItemID
			break
		}
	}
	if submitted.conserveFuelRaw == 0 {
		return submitted, false, false
	}
	// 发电自用可能把原本余氢的主单变成余油。两份报价必须包含完全相同的自用量，
	// 裂解只有在减少争用原料且不改变独立主单的情况下才用于后续燃料重算。
	quote := req
	quote.Quant.Targets = rejected.Plan.Targets
	trial, next, ok := tryOilCracking(ctx, quote, world, rejected.Plan, false)
	raw := submitted.conserveFuelRaw
	if ok && significant(recipeItemRate(rejected.Plan.RawInputs, raw)-recipeItemRate(next.RawInputs, raw)) &&
		expansionSameExternal(rejected.Plan.ExternalInputItemIDs, next.ExternalInputItemIDs) {
		trial.Quant.Targets = req.Quant.Targets
		if plan, err := quant.SolveForIndustry(ctx, trial.Quant); err == nil && plan.FlowGraph.Digest == primary.FlowGraph.Digest {
			submitted.Quant.Scheme.ItemRecipeChoices = trial.Quant.Scheme.ItemRecipeChoices
			return submitted, true, true
		}
	}
	return submitted, false, true
}

// warnOilCracking 在实际选用裂解的交付中提示循环首批原料。
func warnOilCracking(out *Result) {
	if out.Status == "ready" {
		out.Status = "conditional"
	}
	out.Warnings = append(out.Warnings, "采用已解锁的 X 射线裂解消纳精炼油并生产氢和高能石墨。启动时给各裂解炼油厂预充氢，每台开始一轮需 2 个，之后由优先回氢带循环供料。")
}

// fuelConstraint 用本轮新增需求与扣除已有矿机后的余量比较。只有可补勘的矿物才设置 item。
type fuelConstraint struct {
	facility, item      int
	reason              string
	required, available float64
}

// powerFailures 按允许的电源顺序保留原因，不把某一种电源的限制当作整星的结论。
type powerFailures []fuelConstraint

// record 只记录一次选源内各设备的限制，不预扣落选方案的原料。
func (failures *powerFailures) record(id int, blocked fuelConstraint) {
	blocked.facility = id
	*failures = append(*failures, blocked)
}

// powerFailure 同种原料按备选方案的最大需求补勘，不叠加互斥电厂的用量。
func (c *candidate) powerFailure(catalog *facts.Catalog, failures powerFailures) error {
	reasons := make([]string, 0, len(failures))
	for _, failure := range failures {
		device, ok := catalog.Lookup(failure.facility)
		if !ok {
			continue
		}
		reason := failure.reason
		if failure.item != 0 {
			if raw, known := catalog.Lookup(failure.item); known {
				reason = "燃料所需的" + raw.Name + "不足"
			}
			// 供给调查按矿种总量扣款，需加回已经分配给主线及上一轮燃料的原料。
			total := recipeItemRate(c.result.Plan.RawInputs, failure.item) + failure.required
			if failure.required > failure.available && finite(total) {
				i := slices.IndexFunc(c.result.fuelSurvey, func(row quant.ItemRate) bool { return row.ItemID == failure.item })
				if i < 0 {
					c.result.fuelSurvey = append(c.result.fuelSurvey, quant.ItemRate{ItemID: failure.item, RatePerMinute: total})
				} else {
					c.result.fuelSurvey[i].RatePerMinute = max(c.result.fuelSurvey[i].RatePerMinute, total)
				}
			}
		}
		if failure.required > 0 {
			reason += fmt.Sprintf("，新增需求 %s 件/分，已确认余量 %s 件/分", DemandText(failure.required), DeliveryText(failure.available))
		}
		reasons = append(reasons, device.Name+"："+reason)
	}
	if len(reasons) == 0 {
		return fmt.Errorf("没有可自动选择的持续电源，请检查允许的发电设备")
	}
	return fmt.Errorf("%s。%s。请核对燃料来源、临界光子设置及可用电网余量", autoPowerUnavailable, strings.Join(reasons, "。"))
}
