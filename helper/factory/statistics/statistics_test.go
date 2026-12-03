package statistics

// 文件职责：核验统计汇总（Sum）与蓝图实体增强（EnrichBlueprint）在分数负载与多实体聚合下的零漂移有理数精度。
// 使用：由 go test ./helper/factory/statistics 运行；边界：纯单元测试，不依赖蓝图生成器。

import (
	"context"
	"testing"

	"DysonSphereBox/helper/factory/statistics/facts"
	"DysonSphereBox/utils/exact"
)

// TestSumAndEnrichExactArithmetic 职责：核验 3 台电弧熔炉分数负载（2/3）经 Sum 与 EnrichBlueprint 后功率和热值精确闭合。
func TestSumAndEnrichExactArithmetic(t *testing.T) {
	c, err := facts.Load()
	if err != nil {
		t.Fatalf("facts.Load: %v", err)
	}
	// 电弧熔炉 2302：额定工作 0.36 MW = 9/25 MW，待机 0.012 MW = 3/250 MW。
	// 3 台机器、总满载 27/25 MW、利用率 2/3：
	// 期望功率 = (27/25)*(2/3) + (9/250)*(1/3) = 18/25 + 3/250 = 183/250 MW = 0.732 MW。
	util := exact.Frac(2, 3)
	fullCfg := exact.Frac(27, 25)
	linePower := LinePowerRat(c, 2302, 3, util, fullCfg)
	gotExp, err := exact.ParseRational(linePower.ExpectedMWExact)
	if err != nil || !exact.Equal(gotExp, exact.Frac(183, 250)) {
		t.Fatalf("LinePowerRat ExpectedMWExact = %+v (err=%v), want 183/250", linePower.ExpectedMWExact, err)
	}

	line := Line{
		ProductionIndex:   0,
		RecipeID:          1,
		MachineID:         2302,
		MachineName:       "电弧熔炉",
		Count:             3,
		ExactCount:        2,
		ExactCountExact:   exact.FromRat(exact.Int(2)),
		Utilization:       exact.Float64(util),
		UtilizationExact:  exact.FromRat(util),
		Power:             linePower,
		Inputs:            []Rate{NewRate(1001, "铁矿", exact.Int(120))},
		Outputs:           []Rate{NewRate(1101, "铁块", exact.Int(120))},
		NetInputs:         []Rate{NewRate(1001, "铁矿", exact.Int(120))},
		NetOutputs:        []Rate{NewRate(1101, "铁块", exact.Int(120))},
		ConfiguredInputs:  []Rate{NewRate(1001, "铁矿", exact.Int(180))},
		ConfiguredOutputs: []Rate{NewRate(1101, "铁块", exact.Int(180))},
	}
	report := Sum(c, []Line{line}, []Rate{NewRate(1001, "铁矿", exact.Int(120))}, []Rate{NewRate(1101, "铁块", exact.Int(120))}, nil)
	for _, m := range report.Materials {
		res, rErr := exact.ParseRational(m.BalanceResidualExact)
		if rErr != nil || res.Sign() != 0 {
			t.Fatalf("material %d residual = %+v, want 0/1", m.ItemID, m.BalanceResidualExact)
		}
	}
	entities := []Entity{
		{Index: 0, ItemID: 2302, ProductionIndex: 0, AreaIndex: 0, X: 0, Y: 0, Z: 0},
		{Index: 1, ItemID: 2302, ProductionIndex: 0, AreaIndex: 0, X: 2, Y: 0, Z: 0},
		{Index: 2, ItemID: 2302, ProductionIndex: 0, AreaIndex: 0, X: 4, Y: 0, Z: 0},
	}
	if err := EnrichBlueprint(context.Background(), &report, entities, Space{}); err != nil {
		t.Fatalf("EnrichBlueprint: %v", err)
	}
	enrichedExp, err := exact.ParseRational(report.Power.ExpectedMWExact)
	if err != nil || !exact.Equal(enrichedExp, exact.Frac(183, 250)) {
		t.Fatalf("EnrichBlueprint total ExpectedMWExact = %+v (err=%v), want 183/250", report.Power.ExpectedMWExact, err)
	}
	// 每台热力图期望功率应精确等于 61/250 MW。
	for _, h := range report.Heatmap {
		he, hErr := exact.ParseRational(h.ExpectedMWExact)
		if hErr != nil || !exact.Equal(he, exact.Frac(61, 250)) {
			t.Fatalf("heatmap[%d] ExpectedMWExact = %+v (err=%v), want 61/250", h.BuildingIndex, h.ExpectedMWExact, hErr)
		}
	}
}
