package industryworkspace

// 文件职责：验证圈养建议的原料换算与真实存档选址；只核算建议，测试过程不更改存档或产量报告。

import (
	"os"
	"testing"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
	"DysonSphereBox/helper/saveanalysis"
)

// TestFogRecoveryFollowsMaterialFlow 覆盖增产后的原料折算、直接和下游替代以及联产保护。
func TestFogRecoveryFollowsMaterialFlow(t *testing.T) {
	const ore, ingot, steel = 1001, 1101, 1103
	flow := func(item int, amount float64) []quant.ItemRate {
		return []quant.ItemRate{{ItemID: item, RatePerMinute: amount}}
	}
	plan := quant.Result{RawInputs: flow(ore, 100), Targets: []quant.Target{{ItemID: ingot, RatePerMinute: 25}, {ItemID: steel, RatePerMinute: 40}}, Productions: []quant.Production{
		{MainItemID: ingot, RecipeID: 1, OutputCount: 125, Inputs: flow(ore, 100), Outputs: flow(ingot, 125)},
		{MainItemID: steel, RecipeID: 2, OutputCount: 40, Inputs: flow(ingot, 100), Outputs: flow(steel, 40)},
	}}
	gap := industryplan.ResourceGap{ItemID: ore, RequiredPerMinute: 100, AvailablePerMinute: 80, ShortfallPerMinute: 20}
	check := func(want map[int]float64) {
		t.Helper()
		graph, err := quant.BuildFlowGraph(plan)
		if err != nil {
			t.Fatal(err)
		}
		options := fogRecoveryOptions(plan, &graph, gap)
		if len(want) != len(options) {
			t.Fatalf("意外的可替代环节 %+v", options)
		}
		for _, o := range options {
			if want[o.ItemID] != o.CollectPerMinute || o.ReplacesPerMinute != 20 {
				t.Fatalf("物料节省错误 %+v", o)
			}
		}
	}
	check(map[int]float64{ingot: 25, steel: 10})
	// 另一项必要副产物随本环节一同生产，直接减产会中断它的供给。
	plan.Productions[0].Outputs = append(plan.Productions[0].Outputs, quant.ItemRate{ItemID: 1005, RatePerMinute: 10})
	plan.Targets = append(plan.Targets, quant.Target{ItemID: 1005, RatePerMinute: 10})
	check(nil)
}

// TestFogAdviceOnSelectedSave 在指定的真实存档上把一个有意构造的铁矿缺口接到存档事实，核对定位、上限及与正式交付的隔离。
func TestFogAdviceOnSelectedSave(t *testing.T) {
	path := os.Getenv("DSP_FOG_ADVICE_SAVE")
	if path == "" {
		t.Skip("需要原版地面基地存档")
	}
	snapshot, err := saveanalysis.Read(path)
	if err != nil {
		t.Fatal(err)
	}
	selection, _ := Describe("fog-evidence", snapshot)
	q := quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1101, RatePerMinute: 1000}}}
	plan, err := quant.Solve(t.Context(), q)
	if err != nil {
		t.Fatal(err)
	}
	needed := plan.RawInputs[0].RatePerMinute
	b := Bundle{Plan: industryplan.Result{Plan: plan}, Request: Request{Planning: industryplan.Request{Quant: q}}, Report: Report{Status: "infeasible", ResourceGaps: []industryplan.ResourceGap{{ItemID: 1001, RequiredPerMinute: needed, AvailablePerMinute: needed * .85, ShortfallPerMinute: needed * .15}}}}
	b.annotateFogAdvice(snapshot, selection)
	if len(b.Report.FogAdvice) != 1 || len(b.Report.FogAdvice[0].Options) == 0 {
		t.Fatalf("原版存档的建议缺失 %+v", b.Report.FogAdvice)
	}
	op := b.Report.FogAdvice[0].Options[0]
	if op.ItemID != 1101 || op.CollectPerMinute != 150 || len(op.Sites) == 0 || len(op.Sites) > 3 {
		t.Fatalf("修正后的补给数量/候选基地异常 %+v", op)
	}
	for _, site := range op.Sites {
		found := false
		for _, base := range snapshot.GroundBaseZones(site.PlanetID) {
			if base.Realized && base.BaseID == site.BaseID && base.Level == site.Level {
				found = true
			}
		}
		if !found || !snapshot.DarkFogDropAllowed(site.PlanetID, int64(op.ItemID)) {
			t.Fatalf("基地不满足该星掉落条件 %+v", site)
		}
	}
	if b.Report.Exportable || len(b.Report.AchievedTargets) > 0 {
		t.Fatal("圈养建议改变了实际交付")
	}
	t.Logf("快照 %s，铁块需实际回收 %.0f 件/分，候选 %+v", selection.SnapshotID, op.CollectPerMinute, op.Sites)
}
