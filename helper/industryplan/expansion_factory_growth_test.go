package industryplan

import (
	"errors"
	"testing"

	"DysonSphereBox/helper/quant"
)

// TestRepairRetainedFactoryGrowth 保留实证旧块和其他星分工，只迁移增台后无法落位的块。
func TestRepairRetainedFactoryGrowth(t *testing.T) {
	block := func(n int) quant.Production {
		return quant.Production{MachineCount: n, RecipeID: 104, Outputs: []quant.ItemRate{{ItemID: 1127, RatePerMinute: float64(n)}}}
	}
	site := func(id int64, blocks []string, rows ...quant.Production) PlanetPlan {
		return PlanetPlan{PlanetID: id, BlockIDs: blocks, Plan: quant.Result{Productions: rows}}
	}
	one := site(10, []string{"stable", "growth", "tail"}, block(32), block(17), block(12))
	two := site(20, []string{"receiver"}, block(32))
	prior := Result{Verified: true, Planets: []PlanetPlan{one, two}, Actuals: map[int64]PlanetActual{10: {}, 20: {}}}
	trial := Result{Planets: []PlanetPlan{site(10, one.BlockIDs, block(32), block(32), block(12)), two, site(30, []string{"unverified"}, block(32))}}
	planets := map[int64]Planet{10: {ID: 10, Buildable: true}, 20: {ID: 20, Buildable: true}, 30: {ID: 30, Buildable: true}}
	policy := assignment{retainedWorksites: true, moves: map[string]int64{"growth": 10}}
	issue := &FactoryPlacementError{FirstUnplaced: 1, Err: errors.New("制造块未落位")}
	got, id, ok := repairRetainedFactoryGrowth(policy, trial, prior, 10, issue, planets)
	if !ok || id != "growth" || got.moves["growth"] != 20 || got.moves["stable"] != 10 ||
		got.moves["tail"] != 10 || got.moves["receiver"] != 20 || got.moves["unverified"] != 30 ||
		policy.moves["growth"] != 10 {
		t.Fatalf("未按已验证工地保留原前缀：%v，%s，%v", got.moves, id, ok)
	}
	issue.FirstUnplaced = 0
	if _, _, ok := repairRetainedFactoryGrowth(policy, trial, prior, 10, issue, planets); ok {
		t.Fatal("未增台的原块不能冒充新增工序")
	}
	issue.FirstUnplaced = 2
	got, id, ok = repairRetainedFactoryGrowth(policy, trial, prior, 10, issue, planets)
	if !ok || id != "growth" || got.moves["growth"] != 20 || got.moves["tail"] != 10 || got.verifyFirst != 10 {
		t.Fatalf("旧尾块退件时只迁出真实增长的前缀，得到 %v / %q", got.moves, id)
	}
	issue.FirstUnplaced, issue.MinimumPowerMW = 1, 125
	if _, _, ok := repairRetainedFactoryGrowth(policy, trial, prior, 10, issue, planets); ok {
		t.Fatal("实测欠电交给原补电流程")
	}
}
