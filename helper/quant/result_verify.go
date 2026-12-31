package quant

// 文件职责：复核量化结果各层的确切数值和可供前端使用的投影。使用：Solve 成功返回前。边界：不修补溢出、缺失或格式非法的结果。

import (
	"DysonSphereBox/helper/factory/statistics"
)

// validateResultDTO 职责：在 Solve 返回成功前校验全部兼容 float64（含 Statistics 全部分支）均为有限实数且全部 ExactNumber 可在存储位宽上限内无损回读；使用：Solve 收尾边界检查；边界：不修改结果数值，任一溢出或超位宽即报 Q_E_BAD_REQUEST。
func validateResultDTO(res Result) error {
	check := func(v float64) bool { return isFiniteFloat(v) }
	checkPtr := func(p *float64) bool { return p == nil || isFiniteFloat(*p) }
	checkExact := func(e *ExactNumber) bool {
		if e == nil {
			return true
		}
		_, err := ratFromExact(e)
		return err == nil
	}
	if !check(res.LPCost) || !check(res.PowerMW) || !checkExact(res.LPCostExact) || !checkExact(res.PowerMWExact) {
		return qerror("Q_E_BAD_REQUEST", "计算结果的成本或功耗超出兼容数值表示范围，请调小目标产量或权重")
	}
	for _, v := range res.Amounts {
		if !check(v) {
			return qerror("Q_E_BAD_REQUEST", "计算结果汇总数量超出兼容浮点表示范围")
		}
	}
	for _, t := range res.Targets {
		if !check(t.RatePerMinute) || !checkExact(t.Exact) {
			return qerror("Q_E_BAD_REQUEST", "目标速率超出兼容数值表示范围")
		}
	}
	for _, d := range res.DerivedTargets {
		if !check(d.RatePerMinute) || !checkExact(d.Exact) {
			return qerror("Q_E_BAD_REQUEST", "派生目标速率超出兼容数值表示范围")
		}
	}
	checkRates := func(list []ItemRate) bool {
		for _, item := range list {
			if !check(item.RatePerMinute) || !checkExact(item.Exact) {
				return false
			}
		}
		return true
	}
	if !checkRates(res.RawInputs) || !checkRates(res.Leftovers) {
		return qerror("Q_E_BAD_REQUEST", "外部输入或剩余副产物速率超出兼容数值表示范围")
	}
	for _, p := range res.Productions {
		if !check(p.OutputCount) || !check(p.ExactMachineCount) || !check(p.RoundingMargin) || !check(p.PowerMW) ||
			!checkExact(p.OutputExact) || !checkExact(p.RunsPerMinuteExact) || !checkExact(p.ExactMachineCountExact) || !checkExact(p.RoundingMarginExact) || !checkExact(p.PowerMWExact) ||
			!checkRates(p.Inputs) || !checkRates(p.Outputs) {
			return qerror("Q_E_BAD_REQUEST", "产线速率或功耗超出兼容数值表示范围")
		}
		if p.Capacity != nil {
			c := p.Capacity
			if !check(c.OutputPerMinute) || !check(c.OutputPerMachinePerMinute) || !check(c.CyclesPerMinute) || !check(c.Utilization) || !check(c.PowerMW) ||
				!checkExact(c.OutputPerMinuteExact) || !checkExact(c.OutputPerMachinePerMinuteExact) || !checkExact(c.CyclesPerMinuteExact) || !checkExact(c.UtilizationExact) || !checkExact(c.PowerMWExact) ||
				!checkRates(c.Inputs) || !checkRates(c.Outputs) || !checkRates(c.GrossInputs) || !checkRates(c.GrossOutputs) {
				return qerror("Q_E_BAD_REQUEST", "产线满负荷能力超出兼容数值表示范围")
			}
		}
	}
	if res.FlowGraph != nil {
		for _, e := range res.FlowGraph.Edges {
			if !check(e.RatePerMinute) || !checkExact(e.Exact) {
				return qerror("Q_E_BAD_REQUEST", "规范流图边速率超出兼容数值表示范围")
			}
		}
		for _, b := range res.FlowGraph.Balances {
			if !check(b.SupplyPerMinute) || !check(b.DemandPerMinute) || !check(b.DifferencePerMinute) ||
				!checkExact(b.SupplyExact) || !checkExact(b.DemandExact) || !checkExact(b.DifferenceExact) {
				return qerror("Q_E_BAD_REQUEST", "规范流图平衡速率超出兼容数值表示范围")
			}
		}
	}
	for _, bp := range res.Byproducts {
		if !check(bp.ProducedPerMinute) || !check(bp.ImportedPerMinute) || !check(bp.ConsumedPerMinute) || !check(bp.TargetPerMinute) || !check(bp.SurplusPerMinute) ||
			!checkExact(bp.ProducedExact) || !checkExact(bp.ImportedExact) || !checkExact(bp.ConsumedExact) || !checkExact(bp.TargetExact) || !checkExact(bp.SurplusExact) {
			return qerror("Q_E_BAD_REQUEST", "联产收支汇总超出兼容数值表示范围")
		}
	}
	if s := res.Statistics; s != nil {
		checkStatPower := func(pw statistics.Power) bool {
			return check(pw.IdleMW) && check(pw.BaseWorkMW) && check(pw.ConfiguredWorkMW) && check(pw.KnownExpectedMW) && checkPtr(pw.ExpectedMW)
		}
		checkStatThermal := func(th statistics.Thermal) bool {
			return check(th.InputPotentialMW) && check(th.OutputPotentialMW) && check(th.RatedGenerationMW) && check(th.RatedFuelUseMW) && checkPtr(th.DissipationMW)
		}
		checkStatRates := func(rates []statistics.Rate) bool {
			for _, r := range rates {
				if !check(r.RatePerMinute) {
					return false
				}
			}
			return true
		}
		if !checkStatPower(s.Power) || !checkStatThermal(s.Thermal) {
			return qerror("Q_E_BAD_REQUEST", "统计功率或热值超出兼容浮点表示范围")
		}
		if s.Space != nil {
			sp := s.Space
			if !check(sp.BuildingFootprintAreaGrid2) || !check(sp.EnvelopeAreaGrid2) || !check(sp.OccupiedAreaGrid2) || !check(sp.Utilization) || !check(sp.TotalBeltLengthMeters) {
				return qerror("Q_E_BAD_REQUEST", "统计空间指标超出兼容浮点表示范围")
			}
		}
		for _, l := range s.Lines {
			if !check(l.ExactCount) || !check(l.Utilization) || !check(l.PowerMultiplier) || !checkStatPower(l.Power) || !checkStatThermal(l.Thermal) ||
				!checkStatRates(l.Inputs) || !checkStatRates(l.Outputs) || !checkStatRates(l.NetInputs) || !checkStatRates(l.NetOutputs) ||
				!checkStatRates(l.ConfiguredInputs) || !checkStatRates(l.ConfiguredOutputs) {
				return qerror("Q_E_BAD_REQUEST", "统计产线指标超出兼容浮点表示范围")
			}
		}
		for _, b := range s.Buildings {
			if !checkPtr(b.Utilization) || !checkStatPower(b.Power) || !checkStatThermal(b.Thermal) ||
				!checkStatRates(b.Inputs) || !checkStatRates(b.Outputs) || !checkStatRates(b.ConfiguredInputs) || !checkStatRates(b.ConfiguredOutputs) {
				return qerror("Q_E_BAD_REQUEST", "统计建筑分组指标超出兼容浮点表示范围")
			}
		}
		for _, m := range s.Materials {
			if !check(m.Imported) || !check(m.Produced) || !check(m.Consumed) || !check(m.Target) || !check(m.Surplus) ||
				!check(m.GrossInput) || !check(m.GrossOutput) || !check(m.LocalRecycle) || !check(m.BalanceResidual) ||
				!checkPtr(m.HeatValueMJ) || !check(m.ImportPotentialMW) || !check(m.ExportPotentialMW) {
				return qerror("Q_E_BAD_REQUEST", "统计物料指标超出兼容浮点表示范围")
			}
		}
		for _, h := range s.Heatmap {
			if !check(h.X) || !check(h.Y) || !check(h.Z) || !checkPtr(h.Utilization) || !checkPtr(h.ExpectedMW) || !check(h.ConfiguredWorkMW) || !checkStatThermal(h.Thermal) {
				return qerror("Q_E_BAD_REQUEST", "统计热力图指标超出兼容浮点表示范围")
			}
		}
	}
	return nil
}
