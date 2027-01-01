package planet

// 文件职责：用可严格解码的整星蓝图核对矿堆扩采开关、分组和供电限制。

import (
	"math"
	"reflect"
	"testing"

	"DysonSphereBox/helper/blueprint"
	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/saveanalysis/galaxy"
)

func TestClusterReverseDominatedKeepsFullLayoutFallback(t *testing.T) {
	extra := func(rate float64) []MiningCoverage { return []MiningCoverage{{ItemID: 1001, RatePerMinute: rate}} }
	trial := clusterMining{incumbent: extra(360)}
	if !trial.reverseDominated(extra(360), nil) || trial.reverseDominated(extra(720), nil) {
		t.Fatal("同等矿路可以早退，实际增益必须完整核验")
	}
	for _, fallback := range []moduleSubdivision{{usedFastSite: true}, {used: true}, {usedGroupReplay: true}, {replayed: manufacturingPlacementKey{planetID: 1202}}} {
		if trial.reverseDominated(extra(360), &fallback) {
			t.Fatal("末段失败有机会切换工区、从而改变矿路时不能提前丢弃")
		}
	}
}

// TestClusterMiningSelectable 核对同一任务内开关切换、不同矿堆、被占用矿点、实际矿机和合同端口。
func TestClusterMiningSelectable(t *testing.T) {
	input := miningPartialInput(60)
	input.Resources.SHA256 = "矿堆开关"
	input.Resources.Veins[0].GroupID = 7
	addVein := func(id, group int64, lon float64, occupied bool) {
		v := input.Resources.Veins[0]
		v.ID, v.GroupID = id, group
		v.Position = galaxy.Vector{X: 200 * math.Sin(lon), Z: -200 * math.Cos(lon)}
		if occupied {
			v.MinerEntityIDs = []int64{123}
		}
		input.Resources.Veins = append(input.Resources.Veins, v)
	}
	addVein(2, 7, .13, false)
	addVein(3, 8, 1.4, false)
	addVein(4, 7, -.22, true)
	input.Plan.Ports = []industryplan.Port{{ItemID: 1001, Kind: "mining", RatePerMinute: 60}, {ItemID: 1001, Kind: "delivery", RatePerMinute: 60}}
	ctx := WithTemplateCache(t.Context())
	run := func(in ProductionRequest) ProductionResult {
		t.Helper()
		result, err := Generate(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	normal := run(input)
	if len(normal.Mining) != 1 {
		t.Fatalf("普通订单需要一台矿机，实际 %d", len(normal.Mining))
	}
	input.Options.MaximizeMiningOutput = true
	full := run(input)
	if len(full.Mining) <= 1 || !reflect.DeepEqual(full.Actual.Ports, normal.Actual.Ports) || full.RequiredGridMW <= normal.RequiredGridMW {
		t.Fatalf("扩采后必须有新增矿机和用电，原订单端口不变：%d 台、%.3f MW，端口 %v", len(full.Mining), full.RequiredGridMW, full.Actual.Ports)
	}
	doc, err := blueprint.Decode(full.Blueprint, true)
	if err != nil || doc.Summary.ItemCounts[2301] != len(full.Mining) || doc.Summary.ItemCounts[2104] != len(full.Mining) {
		t.Fatalf("蓝图矿机或接驳塔不符：%v", err)
	}
	owners := map[int64]int{}
	var total float64
	var stock int64
	for _, m := range full.Mining {
		total += m.RatePerMinute
		stock += m.NewCoveredItems
		for _, id := range m.VeinIDs {
			owners[id]++
		}
	}
	if owners[1] == 0 || owners[2] == 0 || owners[1] > 4 || owners[2] > 4 || len(owners) != 2 || stock != 10000 {
		t.Fatalf("应只覆盖同堆未占用矿点并去重储量：%v，共 %d 件", owners, stock)
	}
	t.Logf("同一 60 件/分铁矿订单，关闭为 %d 台、%.0f 件/分，开启为 %d 台、%.0f 件/分", len(normal.Mining), normal.Mining[0].RatePerMinute, len(full.Mining), total)
	input.Options.MiningStationLimit = 2
	limited := run(input)
	if limited.StationCount != 2 || len(limited.Mining) != 2 {
		t.Fatalf("两座物流塔只应接出两台矿机：塔 %d，矿机 %d", limited.StationCount, len(limited.Mining))
	}
	input.Options.MaximizeMiningOutput = false
	again := run(input)
	if !reflect.DeepEqual(normal.Mining, again.Mining) || !reflect.DeepEqual(normal.Actual.Ports, again.Actual.Ports) {
		t.Fatal("关闭后仍沿用了扩采缓存")
	}
}

// TestClusterMiningPowerLimit 要求已可施工的目标订单在扩采触及已有电网声明时保留能供电的矿机数量。
func TestClusterMiningPowerLimit(t *testing.T) {
	input := miningPartialInput(60)
	input.Plan.Power = &industryplan.PowerPlan{ExternalGridMW: 100}
	input.Options.MaximizeMiningOutput = true
	input.Options.MiningStationLimit = 2
	two, err := Generate(t.Context(), input)
	if err != nil || len(two.Mining) != 2 || two.Actual.Power == nil {
		t.Fatalf("两台矿机的实际电网需求未得到验证：%v，矿机 %d", err, len(two.Mining))
	}
	input.Options.MiningStationLimit = 0
	input.Plan.Power.ExternalGridMW = two.Actual.Power.RequiredMW + .0001
	result, err := Generate(t.Context(), input)
	if err != nil || len(result.Mining) != 2 || result.Actual.Power == nil || result.Actual.Power.RequiredMW > input.Plan.Power.ExternalGridMW {
		t.Fatalf("有限电网应保留两台可运行矿机：%v，矿机 %d，供电 %+v", err, len(result.Mining), result.Actual.Power)
	}
}

// TestClusterMiningLarge 在低速传送带和分离落点上验证大型矿机的独占矿点、工作倍率与实际多带容量。
func TestClusterMiningLarge(t *testing.T) {
	input := miningPartialInput(60)
	input.Plan.Mines[0].FacilityID = 2316
	input.Plan.Mines[0].FacilityMultiplier = 3
	input.Options.Setting.BeltLv = 1
	input.Options.MaximizeMiningOutput = true
	input.Resources.Veins[0].GroupID = 9
	second := input.Resources.Veins[0]
	second.ID = 2
	// 常规朝东的第一座塔会挡住第二矿点的大矿机。换向后两处矿点都可独立接驳。
	second.Position = galaxy.Vector{X: 200 * math.Sin(.24), Z: -200 * math.Cos(.24)}
	input.Resources.Veins = append(input.Resources.Veins, second)
	result, err := Generate(WithTemplateCache(t.Context()), input)
	if err != nil || len(result.Mining) != 2 {
		t.Fatalf("分离矿点应各落一台大型矿机：%v，实际 %+v，诊断 %v", err, result.Mining, result.Actual.Warnings)
	}
	seen := map[int64]bool{}
	doc, err := blueprint.Decode(result.Blueprint, true)
	if err != nil {
		t.Fatal(err)
	}
	key := miningWitnessKeyFor(input.Plan.Mines[0])
	for _, row := range result.Mining {
		var objects []Object
		for _, b := range doc.Buildings[row.BuildingIndex:] {
			objects = append(objects, Object{Building: b})
		}
		belts, valid := scanMiningWitnessBelts(objects)
		if row.FacilityID != 2316 || len(row.VeinIDs) != 1 || seen[row.VeinIDs[0]] || !valid ||
			row.RatePerMinute <= 360 || row.RatePerMinute != belts.rate(key, 1) {
			t.Fatalf("大型矿机覆盖或黄带限速不符：%+v", row)
		}
		seen[row.VeinIDs[0]] = true
	}
}
