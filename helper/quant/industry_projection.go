package quant

// 文件职责：在已经核对守恒的精确方案和按浮点分块的跨星球施工之间转换。使用：跨星量化入口与旧施工接口。边界：不改变通用 Solve 或精确快照的校验标准。

import (
	"context"
	"slices"
)

// ProjectIndustryTargets 将显式精确目标解析为可缩放的施工目标。使用：跨星球订单、余料预览和扩产试算入口。
// 边界：保留原行序和未提供精确值的目标，不修改请求，不将超过范围或投影后为零的精确目标送入规划。
func ProjectIndustryTargets(targets []Target) ([]Target, error) {
	out := slices.Clone(targets)
	for i, t := range out {
		if t.Exact == nil && t.RateExact == "" {
			continue
		}
		value, err := parseTargetExactRate(t, false)
		if err != nil {
			return nil, err
		}
		if err = exactRateLimitCheck(value, false, "目标每分钟产量"); err != nil {
			return nil, err
		}
		rate := ratFloat64(value)
		if !isFiniteFloat(rate) || rate <= 0 {
			return nil, qerror("Q_E_BAD_REQUEST", "精确目标超出跨星球施工速率的可表示范围")
		}
		out[i] = Target{ItemID: t.ItemID, RatePerMinute: rate}
	}
	return out, nil
}

// SolveForIndustry 使用标准量化求解并按玩家订单、燃料、派生交付和余料加工的顺序返回施工数据。
// 使用：跨星球规划及其补料、燃料重算。边界：同物品的多笔目标不能合并，否则会丢失提货星球或发电自用的归属。
// 逻辑流：1. 完整求解并复核精确方案 => 2. 按原请求顺序恢复各笔已验证目标 => 3. 对施工副本统一投影并重建流图。
func SolveForIndustry(parent context.Context, req Request) (Result, error) {
	plan, err := Solve(parent, req)
	if err != nil {
		return Result{}, err
	}
	targets, err := ProjectIndustryTargets(req.Targets)
	if err != nil {
		return Result{}, err
	}
	for _, dt := range plan.DerivedTargets {
		targets = append(targets, Target{ItemID: dt.ItemID, RatePerMinute: dt.RatePerMinute})
	}
	plan.Targets = append(targets, plan.ByproductTargets...)
	return projectVerifiedIndustryPlan(parent, plan)
}

// ProjectIndustryPlan 将外部精确量化结果转换为可按比例拆分的施工副本。使用：旧分块接口接受精确方案时调用。
// 边界：仅完整精确快照才能转换，先独立检查原料、目标、产能和精确守恒。纯旧方案保持原样并由原有施工流程复核。
func ProjectIndustryPlan(ctx context.Context, plan Result) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if !resultHasAnyExact(plan) {
		return plan, nil
	}
	d, err := LoadDataset(plan.Dataset)
	if err != nil {
		return Result{}, err
	}
	if _, err = BuildFlowGraphContext(ctx, plan); err != nil {
		return Result{}, err
	}
	for _, p := range plan.Productions {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if !productionHasAnyExact(p) {
			return Result{}, qerror("Q_E_BAD_REQUEST", "分块前的精确方案缺少产线精确字段")
		}
		if err := VerifyProductionCapacity(d, p); err != nil {
			return Result{}, err
		}
	}
	if err := validateResultDTO(plan); err != nil {
		return Result{}, err
	}
	return projectVerifiedIndustryPlan(ctx, plan)
}

// projectVerifiedIndustryPlan 只复制施工要改写的字段。使用：完整求解或外部方案核验后。边界：只读统计仍保留原精确汇总，流图按实际施工输入重新建立。
func projectVerifiedIndustryPlan(ctx context.Context, plan Result) (Result, error) {
	plan.PowerMWExact, plan.LPCostExact = nil, nil
	plan.Targets = industryTargets(plan.Targets)
	plan.ByproductTargets = industryTargets(plan.ByproductTargets)
	plan.DerivedTargets = slices.Clone(plan.DerivedTargets)
	for i := range plan.DerivedTargets {
		plan.DerivedTargets[i].Exact = nil
	}
	plan.RawInputs = industryRates(plan.RawInputs)
	plan.UnsupportedInputs = industryRates(plan.UnsupportedInputs)
	plan.Leftovers = industryRates(plan.Leftovers)
	plan.Productions = slices.Clone(plan.Productions)
	for i := range plan.Productions {
		p := &plan.Productions[i]
		p.OutputExact, p.RunsPerMinuteExact, p.ExactMachineCountExact, p.RoundingMarginExact, p.PowerMWExact = nil, nil, nil, nil, nil
		p.Inputs, p.Outputs = industryRates(p.Inputs), industryRates(p.Outputs)
		p.Capacity = stripCapacityExact(p.Capacity)
		p.TargetItemIDs = slices.Clone(p.TargetItemIDs)
	}
	graph, err := BuildFlowGraphContext(ctx, plan)
	if err != nil {
		return Result{}, err
	}
	plan.FlowGraph = &graph
	return plan, nil
}

// industryTargets 保存施工使用的各笔目标投影。使用：原订单和可选交付。边界：不在浮点缩放后留用原精确文本。
func industryTargets(targets []Target) []Target {
	out := slices.Clone(targets)
	for i := range out {
		out[i].RateExact, out[i].Exact = "", nil
	}
	return out
}

// industryRates 复制需要按分星结果重新切分的流量。使用：施工产线、原料与余量。边界：不改动原精确方案。
func industryRates(rates []ItemRate) []ItemRate {
	out := slices.Clone(rates)
	for i := range out {
		out[i].Exact = nil
	}
	return out
}
