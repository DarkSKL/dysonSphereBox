package quant

// 文件职责：核验 ProductionFacts、Dataset 原始词法 JSON 深拷贝保持、EqualFlowEdge 值等价及 BuildStatistics 无损精确字段。
// 使用：由 go test ./helper/quant 运行；边界：覆盖原版配方、同物品原料兼供剂、油氢循环与纯旧快照兼容边界。

import (
	"context"
	"encoding/json"
	"math"
	"math/big"
	"testing"

	"DysonSphereBox/utils/exact"
)

// TestProductionFactsAndDatasetRoundTrip 职责：验证 59 铁块/min、#107 原料兼供剂、#106 一点增产及 Dataset JSON 克隆后精确词法保持。
func TestProductionFactsAndDatasetRoundTrip(t *testing.T) {
	d, err := LoadDataset("Vanilla")
	if err != nil {
		t.Fatalf("LoadDataset: %v", err)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatalf("json.Marshal(Dataset): %v", err)
	}
	var cloned Dataset
	if err := json.Unmarshal(raw, &cloned); err != nil {
		t.Fatalf("json.Unmarshal(Dataset): %v", err)
	}
	if len(cloned.ExactItems) != len(d.ExactItems) || len(cloned.ExactRecipes) != len(d.ExactRecipes) {
		t.Fatalf("Dataset JSON round-trip lost exact lexical maps: items %d vs %d, recipes %d vs %d", len(cloned.ExactItems), len(d.ExactItems), len(cloned.ExactRecipes), len(d.ExactRecipes))
	}

	// 1. 59 铁块/min 精确基准：M=59/60, N=1, margin=1/60, full=60, power=177/500, fullPower=9/25。
	res59, err := Solve(context.Background(), Request{
		Dataset: "Vanilla",
		Targets: []Target{{ItemID: 1101, RatePerMinute: 59, RateExact: "59"}},
	})
	if err != nil {
		t.Fatalf("Solve 59 iron: %v", err)
	}
	if len(res59.Productions) != 1 {
		t.Fatalf("expected 1 production, got %d", len(res59.Productions))
	}
	f59, err := ValidatedProductionFacts(&cloned, res59.Productions[0])
	if err != nil {
		t.Fatalf("ValidatedProductionFacts 59 iron: %v", err)
	}
	if !f59.StrictExact ||
		!exact.Equal(f59.ExactMachineCount, exact.Frac(59, 60)) ||
		f59.MachineCount != 1 ||
		!exact.Equal(f59.RoundingMargin, exact.Frac(1, 60)) ||
		!exact.Equal(f59.FullOutputPerMinute, exact.Int(60)) ||
		!exact.Equal(f59.PowerMW, exact.Frac(177, 500)) ||
		!exact.Equal(f59.FullPowerMW, exact.Frac(9, 25)) {
		t.Fatalf("59 iron facts mismatch: %+v", f59)
	}
	// 验证 Clone 隔离：修改克隆体不会污染原事实。
	f59Copy := f59.Clone()
	f59Copy.ExactMachineCount.SetInt64(999)
	if !exact.Equal(f59.ExactMachineCount, exact.Frac(59, 60)) {
		t.Fatalf("ProductionFacts.Clone leaked mutation")
	}

	// 2. 验证 EqualFlowEdge 在 JSON 往返后（Exact 指针地址不同）仍判等，改值后判不等。
	edge := res59.FlowGraph.Edges[0]
	edgeBytes, _ := json.Marshal(edge)
	var edgeCopy FlowEdge
	if err := json.Unmarshal(edgeBytes, &edgeCopy); err != nil {
		t.Fatalf("unmarshal edge: %v", err)
	}
	if edge.Exact == edgeCopy.Exact {
		t.Fatalf("expected distinct Exact pointer after JSON round-trip")
	}
	if !EqualFlowEdge(edge, edgeCopy) {
		t.Fatalf("EqualFlowEdge should be true after JSON round-trip")
	}
	edgeCopy.Exact = ToExactNumber(exact.Int(58))
	if EqualFlowEdge(edge, edgeCopy) {
		t.Fatalf("EqualFlowEdge should detect rate mismatch")
	}

	// 3. 验证 #107（增产剂 Mk.II）使用 1 点（Mk.I 增产剂 1141）加速喷涂时，
	// 1141 兼作配方原料（2/run）与供剂（(2+1)/12 = 1/4/run），合计 9/4/run。
	r107Idx := cloned.RecipeByID[107]
	scheme := Scheme{SchemeForRecipe: make([]RecipeScheme, len(cloned.Recipes))}
	scheme.SchemeForRecipe[r107Idx] = RecipeScheme{Building: 0, ProductionMode: 1, IncreasePoints: 1}
	res107, err := Solve(context.Background(), Request{
		Dataset:  "Vanilla",
		Targets:  []Target{{ItemID: 1142, RatePerMinute: 60, RateExact: "60"}},
		Scheme:   scheme,
		Settings: Settings{MineralizeList: map[string]bool{"增产剂 Mk.I": true, "金刚石": true}},
	})
	if err != nil {
		t.Fatalf("Solve #107: %v", err)
	}
	var prod107 *Production
	for i := range res107.Productions {
		if res107.Productions[i].RecipeID == 107 {
			prod107 = &res107.Productions[i]
			break
		}
	}
	if prod107 == nil {
		t.Fatalf("missing recipe #107 in result productions: %+v", res107.Productions)
	}
	f107, err := ValidatedProductionFacts(&cloned, *prod107)
	if err != nil {
		t.Fatalf("ValidatedProductionFacts #107: %v", err)
	}
	if f107.SprayItemID != 1141 ||
		!exact.Equal(f107.RecipeInputPerRun[1141], exact.Int(2)) ||
		!exact.Equal(f107.SprayInputPerRun, exact.Frac(1, 4)) ||
		!exact.Equal(f107.GrossInputPerRun[1141], exact.Frac(9, 4)) {
		t.Fatalf("#107 role split mismatch: sprayID=%d recipe=%v spray=%v gross=%v",
			f107.SprayItemID, f107.RecipeInputPerRun[1141], f107.SprayInputPerRun, f107.GrossInputPerRun[1141])
	}

	// 4. 验证 #106（增产剂 Mk.I）1 点增产每次净产出 = 9/8 - 1/12 = 25/24。
	r106Idx := cloned.RecipeByID[106]
	scheme106 := Scheme{SchemeForRecipe: make([]RecipeScheme, len(cloned.Recipes))}
	scheme106.SchemeForRecipe[r106Idx] = RecipeScheme{Building: 0, ProductionMode: 2, IncreasePoints: 1}
	res106, err := Solve(context.Background(), Request{
		Dataset: "Vanilla",
		Targets: []Target{{ItemID: 1141, RatePerMinute: 25, RateExact: "25"}},
		Scheme:  scheme106,
	})
	if err != nil {
		t.Fatalf("Solve #106: %v", err)
	}
	var prod106 *Production
	for i := range res106.Productions {
		if res106.Productions[i].RecipeID == 106 {
			prod106 = &res106.Productions[i]
			break
		}
	}
	if prod106 == nil {
		t.Fatalf("missing recipe #106 in result productions")
	}
	f106, err := ValidatedProductionFacts(&cloned, *prod106)
	if err != nil {
		t.Fatalf("ValidatedProductionFacts #106: %v", err)
	}
	if !exact.Equal(f106.NetPerRun[1141], exact.Frac(25, 24)) || !exact.Equal(f106.RunsPerMinute, exact.Int(24)) {
		t.Fatalf("#106 1pt extra mismatch: netPerRun=%v runs=%v", f106.NetPerRun[1141], f106.RunsPerMinute)
	}

	// 5. 验证 BuildStatistics 输出无损 Exact 字段。
	if res59.Statistics == nil || res59.Statistics.Power.ExpectedMWExact == nil || len(res59.Statistics.Lines) != 1 || res59.Statistics.Lines[0].UtilizationExact == nil {
		t.Fatalf("BuildStatistics missing exact fields on 59 iron")
	}
	utilGot, err := exact.ParseRational(res59.Statistics.Lines[0].UtilizationExact)
	if err != nil || !exact.Equal(utilGot, exact.Frac(59, 60)) {
		t.Fatalf("Statistics line utilization = %+v (err=%v), want 59/60", res59.Statistics.Lines[0].UtilizationExact, err)
	}

	// 6. 验证临时兼容彻底移除：注入旧蓝图 15-ULP 漂移余量（1 - 59.0/60.0）必须被严格拒绝。
	driftedProd := res59.Productions[0]
	a59, b60 := 59.0, 60.0
	driftedProd.RoundingMargin = 1.0 - a59/b60
	if _, err := ValidatedProductionFacts(&cloned, driftedProd); err == nil {
		t.Fatalf("expected ValidatedProductionFacts to reject 15-ULP drifted RoundingMargin after shim removal")
	}
}

// TestQuantUnderflowExactTarget 职责：复现并核验极小正目标（如 10^-322 铁块/min，精确台数投影下溢至 0）与下溢物料速率在 strictExact 下的无损求解与复核。
func TestQuantUnderflowExactTarget(t *testing.T) {
	d, err := LoadDataset("Vanilla")
	if err != nil {
		t.Fatalf("LoadDataset: %v", err)
	}

	// 1. 铁块 1e-322/min：精确台数为 1e-322/60 ≈ 1.67e-324，float64 投影为 0，必须正常求解且通过统计和事实复核。
	resTiny, err := Solve(context.Background(), Request{
		Dataset: "Vanilla",
		Targets: []Target{{ItemID: 1101, RatePerMinute: 1e-322}},
	})
	if err != nil {
		t.Fatalf("Solve 1e-322 iron ingot failed: %v", err)
	}
	if len(resTiny.Productions) != 1 {
		t.Fatalf("expected 1 production, got %d", len(resTiny.Productions))
	}
	p := resTiny.Productions[0]
	if p.MachineCount != 1 || p.ExactMachineCount != 0 {
		t.Fatalf("expected MachineCount=1 and underflowed ExactMachineCount=0, got count=%d exactFloat=%g", p.MachineCount, p.ExactMachineCount)
	}
	facts, err := ValidatedProductionFacts(d, p)
	if err != nil {
		t.Fatalf("ValidatedProductionFacts on underflowed machine count: %v", err)
	}
	if facts.ExactMachineCount.Sign() <= 0 || facts.OutputPerMinute.Sign() <= 0 {
		t.Fatalf("expected positive exact facts, got output=%v machines=%v", facts.OutputPerMinute, facts.ExactMachineCount)
	}

	// 2. 物品速率本身投影下溢至 0（如 5e-324 铁块外供 + 齿轮 1/min，或直接 5e-324 钢材/铁块导致物料速率 < 2.5e-324 下溢为 0）。
	// 齿轮 #16 (1201) 消耗 1 铁块/run，用 math.SmallestNonzeroFloat64/2 级精确有理数目标 1/10^324 验证物料速率投影为 0 仍可无损通过。
	den324 := new(big.Int).Exp(big.NewInt(10), big.NewInt(324), nil)
	tinyRat := new(big.Rat).SetFrac(big.NewInt(1), den324)
	resSub, err := Solve(context.Background(), Request{
		Dataset: "Vanilla",
		Targets: []Target{{ItemID: 1101, RatePerMinute: 0, Exact: ToExactNumber(tinyRat)}},
	})
	if err != nil {
		t.Fatalf("Solve 1e-324 iron ingot via Exact failed: %v", err)
	}
	if len(resSub.Productions) != 1 || resSub.Productions[0].OutputCount != 0 || resSub.Productions[0].Inputs[0].RatePerMinute != 0 {
		t.Fatalf("expected underflowed float projection 0 for 1e-324 production: %+v", resSub.Productions)
	}
	if _, err := ValidatedProductionFacts(d, resSub.Productions[0]); err != nil {
		t.Fatalf("ValidatedProductionFacts rejected valid 1e-324 underflowed item rates: %v", err)
	}
	// 但若 Exact 本身非正（0/1），仍必须被拒绝。
	zeroProd := resSub.Productions[0]
	zeroProd.Inputs = append([]ItemRate{}, zeroProd.Inputs...)
	zeroProd.Inputs[0].Exact = ToExactNumber(exact.Zero())
	if _, err := ValidatedProductionFacts(d, zeroProd); err == nil {
		t.Fatalf("expected ValidatedProductionFacts to reject 0/1 item rate")
	}

	// 3. 1 齿轮/min + 5e-324 铁块配额（真实可解混合驱动）。
	resCap, err := Solve(context.Background(), Request{
		Dataset:       "Vanilla",
		Targets:       []Target{{ItemID: 1201, RatePerMinute: 1, RateExact: "1"}},
		FixedSupplies: []FixedSupply{{ItemID: 1101, RatePerMinute: math.SmallestNonzeroFloat64, Mode: "cap"}},
	})
	if err != nil {
		t.Fatalf("Solve 1 gear + smallest float iron cap failed: %v", err)
	}
	if resCap.FlowGraph == nil || len(resCap.FlowGraph.Edges) == 0 {
		t.Fatalf("expected valid flow graph for 1 gear + tiny iron cap")
	}

	// 4. 10^-324 铁块作为 FixedSupply.Exact 吃满正推齿轮扩展（超过 256 字符的长精确值往返）。
	gearRecipeID := d.Recipes[d.Choices["齿轮"][0]].ID
	resTinySupply, err := Solve(context.Background(), Request{
		Dataset:       "Vanilla",
		FixedSupplies: []FixedSupply{{ItemID: 1101, RatePerMinute: 0, Exact: ToExactNumber(tinyRat), Mode: "exact"}},
		Extensions:    []RecipeExtension{{RecipeID: gearRecipeID, MainItemID: 1201, ConsumeItemID: 1101, Role: "forward", DeliverProduct: true}},
	})
	if err != nil {
		t.Fatalf("Solve 1e-324 FixedSupply.Exact -> gear failed: %v", err)
	}
	if len(resTinySupply.DerivedTargets) != 1 || resTinySupply.DerivedTargets[0].ItemID != 1201 {
		t.Fatalf("expected derived gear target from 1e-324 iron supply, got %+v", resTinySupply.DerivedTargets)
	}
	gotGear, err := ParseExactNumber(resTinySupply.DerivedTargets[0].Exact)
	if err != nil || !exact.Equal(gotGear, tinyRat) {
		t.Fatalf("derived gear rate = %+v (err=%v), want 1/10^324", resTinySupply.DerivedTargets[0].Exact, err)
	}
}

// TestValidatedProductionFactsRejectsInflatedMachineCount 职责：复现 59 铁块/min 伪造 2 台自洽精确快照（余量 61/60、负载 59/120），验证必须被拒绝。
func TestValidatedProductionFactsRejectsInflatedMachineCount(t *testing.T) {
	d, err := LoadDataset("Vanilla")
	if err != nil {
		t.Fatalf("LoadDataset: %v", err)
	}
	res59, err := Solve(context.Background(), Request{
		Dataset: "Vanilla",
		Targets: []Target{{ItemID: 1101, RatePerMinute: 59, RateExact: "59"}},
	})
	if err != nil {
		t.Fatalf("Solve 59 iron: %v", err)
	}
	p := res59.Productions[0]
	fact, err := configuredRecipeFactForProduction(d, p)
	if err != nil {
		t.Fatalf("configuredRecipeFactForProduction: %v", err)
	}
	exactM := exact.Frac(59, 60)
	inflated := p
	inflated.MachineCount = 2
	margin2 := exact.Sub(exact.Int(2), exactM) // 61/60
	inflated.RoundingMargin = exact.Float64(margin2)
	inflated.RoundingMarginExact = ToExactNumber(margin2)
	cap2, err := fact.buildCapacity(d, p.MainItemID, 2, exactM)
	if err != nil {
		t.Fatalf("buildCapacity(2): %v", err)
	}
	inflated.Capacity = cap2

	if _, err := ValidatedProductionFacts(d, inflated); err == nil {
		t.Fatalf("expected ValidatedProductionFacts to reject inflated MachineCount=2 when ceil(59/60)=1")
	}
}
