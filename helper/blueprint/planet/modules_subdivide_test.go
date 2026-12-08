package planet

import (
	"math"
	"reflect"
	"slices"
	"testing"

	"DysonSphereBox/helper/industryplan"
	"DysonSphereBox/helper/quant"
)

// TestNarrowKimberliteKeepsContract 复核一级带金伯利窄工区的速率、喷涂与整块后备。
func TestNarrowKimberliteKeepsContract(t *testing.T) {
	dataset, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	index := dataset.RecipeByID[61]
	diamond := dataset.ByID[1112].Name
	request := quant.Request{
		Dataset:  "Vanilla",
		Targets:  []quant.Target{{ItemID: 1112, RatePerMinute: 3200}},
		Settings: quant.Settings{MineralizeList: map[string]bool{dataset.ByID[1012].Name: true, dataset.ByID[1143].Name: true}},
		Scheme: quant.Scheme{
			ItemRecipeChoices: map[string]int{diamond: slices.Index(dataset.Choices[diamond], index) + 1},
			SchemeForRecipe:   make([]quant.RecipeScheme, len(dataset.Recipes)),
		},
	}
	request.Scheme.SchemeForRecipe[index] = quant.RecipeScheme{Building: slices.Index(dataset.Recipes[index].Factories, 2302), ProductionMode: 2, IncreasePoints: 4}
	plan, err := quant.Solve(t.Context(), request)
	if err != nil || len(plan.Productions) != 1 || plan.Productions[0].MachineCount != 32 || plan.Productions[0].RecipeID != 61 {
		t.Fatalf("金伯利合同不符：%+v %v", plan.Productions, err)
	}
	site := industryplan.PlanetPlan{Plan: plan, BlockIDs: []string{"diamond"}}
	narrow, parents, err := subdivideWideRecipes(t.Context(), site, 1, true)
	if err != nil || !slices.Equal(parents, []int{0, 0}) || narrow.Plan.Productions[0].MachineCount != 18 || narrow.Plan.Productions[1].MachineCount != 14 {
		t.Fatalf("窄工区不符：%+v %v", narrow.Plan.Productions, err)
	}
	inputs := map[int]float64{}
	var output float64
	for _, row := range narrow.Plan.Productions {
		output += row.OutputCount
		for _, item := range row.Capacity.GrossInputs {
			inputs[item.ItemID] += item.RatePerMinute
		}
	}
	if math.Abs(output-3200) > 1e-6 || math.Abs(inputs[1012]-1280) > 1e-6 || math.Abs(inputs[1143]-64./3) > 1e-6 {
		t.Fatalf("切分后的机组产量或投入改变：%v %v", output, inputs)
	}
	for _, tc := range []struct {
		belt   int
		narrow bool
	}{{1, false}, {2, true}} {
		whole, sources, err := subdivideWideRecipes(t.Context(), site, tc.belt, tc.narrow)
		if err != nil || len(sources) != 0 || !reflect.DeepEqual(whole, site) {
			t.Fatalf("整块尺寸被改动：%+v %v", tc, err)
		}
	}
}

// TestWideRecipePreservesAssignment 验证实物分块保留原分工编号、工序流量、额定能力与未拆分的普通工序。
func TestWideRecipePreservesAssignment(t *testing.T) {
	ctx := t.Context()
	dataset, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	request := quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 6006, RatePerMinute: 2000}}}
	for _, recipe := range dataset.Recipes {
		setting := quant.RecipeScheme{}
		if recipe.Proliferator&2 != 0 {
			setting.ProductionMode, setting.IncreasePoints = 2, 4
		}
		request.Scheme.SchemeForRecipe = append(request.Scheme.SchemeForRecipe, setting)
	}
	base, err := quant.Solve(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	base, err = industryplan.SplitProductions(ctx, base, 32)
	if err != nil {
		t.Fatal(err)
	}
	var matrix quant.Production
	for _, row := range base.Productions {
		if row.MainItemID == 6006 && row.MachineCount == 32 {
			matrix = row
			break
		}
	}
	if matrix.Capacity == nil || len(matrix.Inputs) < 7 {
		t.Fatal("测试需要具备可信额定能力的七路进料合同")
	}
	ordinary := moduleRegionTestPlan(t, ctx, 60).Productions[0]
	base, err = manufacturingMaterial(ctx, base, []quant.Production{ordinary, matrix}, 0)
	if err != nil {
		t.Fatal(err)
	}
	site := industryplan.PlanetPlan{PlanetID: 303, Plan: base, BlockIDs: []string{"铸造", "研究"}}
	built, parents, err := subdivideWideRecipes(ctx, site, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(parents, []int{0, 1, 1, 1, 1}) || len(site.Plan.Productions) != 2 || !reflect.DeepEqual(site.BlockIDs, []string{"铸造", "研究"}) ||
		built.PlanetID != site.PlanetID || built.BlockIDs[0] != "铸造" || built.BlockIDs[1] == built.BlockIDs[4] || !reflect.DeepEqual(built.Plan.Productions[0], ordinary) {
		t.Fatalf("原星、原块或施工小块映射错误：%v %v", parents, built.BlockIDs)
	}
	var amount, rated float64
	for _, row := range built.Plan.Productions[1:] {
		if row.MachineCount != 8 {
			t.Fatal("施工小块机器数", row.MachineCount)
		}
		amount += row.OutputCount
		rated += row.Capacity.OutputPerMinute
	}
	if math.Abs(amount-matrix.OutputCount) > 1e-6 || math.Abs(rated-matrix.Capacity.OutputPerMinute) > 1e-6 || built.Plan.FlowGraph == nil {
		t.Fatal("分块改变了净产量、额定产能或供需图", amount, rated)
	}
}

// TestWorksSplitOnlyWithWideFeed 验证相同设备配方在黄带高额定流量才分拆，保持同星机数与各项流量。
func TestWorksSplitOnlyWithWideFeed(t *testing.T) {
	t.Run("高能石墨", func(t *testing.T) {
		testWideFeedSplit(t, 1109, 17, 1199.8228023761394, 1006, 1143, false)
	})
	t.Run("石墨烯", func(t *testing.T) {
		testWideFeedSplit(t, 1123, 31, 1599.77279941663, 1109, 1116, false)
	})
	t.Run("碳纳米管", func(t *testing.T) {
		testWideFeedSplit(t, 1124, 33, 1199.654640922391, 1123, 1106, false)
	})
	t.Run("增产剂 II", func(t *testing.T) {
		testWideFeedSplit(t, 1142, 107, 1796.3556633491507, 1141, 1112, true)
	})
	t.Run("增产剂 III", func(t *testing.T) {
		testWideFeedSplit(t, 1143, 108, 862.6035214838639, 1142, 1124, false)
	})
}

// testWideFeedSplit 使用真实配方与产能设置，复核分块后原料、机器和产量总量。
func testWideFeedSplit(t *testing.T, item, recipeID int, rate float64, feedA, feedB int, greenSplit bool) {
	ctx := t.Context()
	dataset, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	request := quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: item, RatePerMinute: rate}},
		Settings: quant.Settings{MineralizeList: map[string]bool{dataset.ByID[feedA].Name: true, dataset.ByID[feedB].Name: true, dataset.ByID[1143].Name: item != 1143}},
		Scheme:   quant.Scheme{ItemRecipeChoices: map[string]int{dataset.ByID[item].Name: 1}}}
	for _, recipe := range dataset.Recipes {
		setting := quant.RecipeScheme{}
		if recipe.ID == recipeID {
			setting.ProductionMode, setting.IncreasePoints = 2, 4
		}
		request.Scheme.SchemeForRecipe = append(request.Scheme.SchemeForRecipe, setting)
	}
	plan, err := quant.Solve(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	var row quant.Production
	for _, production := range plan.Productions {
		if production.RecipeID == recipeID {
			row = production
			break
		}
	}
	if row.Capacity == nil || row.MachineCount != 32 || (recipeID != 17 && len(row.Capacity.GrossInputs) != 3 || recipeID == 17 && len(row.Capacity.GrossInputs) != 2) {
		t.Fatalf("需要真实32台喷涂工序，得到 %+v", row)
	}
	plan, err = manufacturingMaterial(ctx, plan, []quant.Production{row}, 0)
	if err != nil {
		t.Fatal(err)
	}
	site := industryplan.PlanetPlan{PlanetID: 101, Plan: plan, BlockIDs: []string{"graphene"}}
	levels := []int{4, 1, 1}
	if greenSplit {
		levels[1] = 4
	}
	for index, want := range levels {
		level := index + 1
		result, parents, err := subdivideWideRecipes(ctx, site, level, false)
		if err != nil || len(result.Plan.Productions) != want || want > 1 && len(parents) != want || want == 1 && len(parents) != 0 {
			t.Fatalf("带档%d：%d块 父映射%v：%v", level, len(result.Plan.Productions), parents, err)
		}
		count := 0
		actual := map[int]float64{}
		totalOut := 0.
		for _, part := range result.Plan.Productions {
			count += part.MachineCount
			totalOut += part.OutputCount
			for _, input := range part.Inputs {
				actual[input.ItemID] += input.RatePerMinute
			}
		}
		if count != row.MachineCount || math.Abs(totalOut-row.OutputCount) > 1e-6 {
			t.Fatal("改变了设备或净产出")
		}
		for _, input := range row.Inputs {
			if math.Abs(actual[input.ItemID]-input.RatePerMinute) > 1e-6 {
				t.Fatalf("原料 %d 改变", input.ItemID)
			}
		}
	}
}

// TestNarrowCarbonWorksStayIndependent 仅阻止被拆小的碳材料重新加入大型直接组合。
func TestNarrowCarbonWorksStayIndependent(t *testing.T) {
	rows := []quant.Production{{RecipeID: 31, MachineCount: 32}, {RecipeID: 33, MachineCount: 32}, {RecipeID: 33, MachineCount: 16}, {RecipeID: 17, MachineCount: 32}}
	parts := []quant.Production{{RecipeID: 31, MachineCount: 16}, {RecipeID: 33, MachineCount: 8}, rows[2], rows[3]}
	graph := directModules{{2: 10}, {2: 10, 3: 5}, {0: 10, 1: 10, 3: 2}, {1: 5, 2: 2}}
	isolateNarrowFeedWorks(graph, rows, parts, []int{0, 1, 2, 3})
	if !reflect.DeepEqual(graph, directModules{nil, nil, {3: 2}, {2: 2}}) {
		t.Fatalf("修改了其它直接组合或未保住小工区边界：%v", graph)
	}
}

// TestRefinerySplitKeepsBothOutputs 验证原油精炼按单条成品带的实际额定容量切块，氢和精炼油不能丢失。
func TestRefinerySplitKeepsBothOutputs(t *testing.T) {
	ctx := t.Context()
	dataset, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	req := quant.Request{
		Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1114, RatePerMinute: 1199.5353700891765}},
		Settings: quant.Settings{MineralizeList: map[string]bool{dataset.ByID[1007].Name: true, dataset.ByID[1143].Name: true}},
	}
	for _, recipe := range dataset.Recipes {
		setting := quant.RecipeScheme{}
		if recipe.ID == 16 {
			setting.ProductionMode, setting.IncreasePoints = 2, 4
		}
		req.Scheme.SchemeForRecipe = append(req.Scheme.SchemeForRecipe, setting)
	}
	plan, err := quant.Solve(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Productions) != 1 || plan.Productions[0].RecipeID != 16 || plan.Productions[0].MachineCount != 32 {
		t.Fatalf("测试需要32台双出料油厂，得到 %+v", plan.Productions)
	}
	row := plan.Productions[0]
	for i, size := range []int{8, 16, 16} {
		result, _, err := subdivideWideRecipes(ctx, industryplan.PlanetPlan{Plan: plan}, i+1, false)
		if err != nil || len(result.Plan.Productions) != 32/size {
			t.Fatalf("带档%d分块错误 %+v: %v", i+1, result.Plan.Productions, err)
		}
		inputs, outputs := map[int]float64{}, map[int]float64{}
		for _, part := range result.Plan.Productions {
			if part.MachineCount != size {
				t.Fatalf("带档%d，设备数得到%d，预期%d", i+1, part.MachineCount, size)
			}
			for _, input := range part.Capacity.GrossInputs {
				inputs[input.ItemID] += input.RatePerMinute
			}
			for _, output := range part.Capacity.GrossOutputs {
				outputs[output.ItemID] += output.RatePerMinute
			}
		}
		for _, input := range row.Capacity.GrossInputs {
			if math.Abs(inputs[input.ItemID]-input.RatePerMinute) > 1e-6 {
				t.Fatalf("带档%d改变了原料%d额定量", i+1, input.ItemID)
			}
		}
		for _, output := range row.Capacity.GrossOutputs {
			if math.Abs(outputs[output.ItemID]-output.RatePerMinute) > 1e-6 {
				t.Fatalf("带档%d改变了产品%d额定量", i+1, output.ItemID)
			}
		}
	}
}

// TestNarrowColliderKeepsWholeFallback 使用实单粒子对撞机产耗检查窄工区与原尺寸分支。
func TestNarrowColliderKeepsWholeFallback(t *testing.T) {
	ctx := t.Context()
	dataset, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	request := quant.Request{Dataset: "Vanilla", Targets: []quant.Target{{ItemID: 1127, RatePerMinute: 300}}, Settings: quant.Settings{MineralizeList: map[string]bool{}}}
	for _, item := range []int{1206, 1101, 1121, 1143} {
		request.Settings.MineralizeList[dataset.ByID[item].Name] = true
	}
	for _, recipe := range dataset.Recipes {
		s := quant.RecipeScheme{}
		if recipe.ID == 104 {
			s.ProductionMode, s.IncreasePoints = 2, 4
		}
		request.Scheme.SchemeForRecipe = append(request.Scheme.SchemeForRecipe, s)
	}
	plan, err := quant.Solve(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	site := industryplan.PlanetPlan{Plan: plan}
	if len(plan.Productions) != 1 || plan.Productions[0].MachineCount != 32 {
		t.Fatalf("不是32台奇异物质合同：%+v", plan.Productions)
	}
	narrow, parents, err := subdivideWideRecipes(ctx, site, 1, true)
	if err != nil || len(parents) != 4 {
		t.Fatalf("窄区：%v %v", parents, err)
	}
	count, out := 0, 0.
	for _, p := range narrow.Plan.Productions {
		if p.MachineCount != 8 {
			t.Fatalf("非8台：%d", p.MachineCount)
		}
		count += p.MachineCount
		out += p.OutputCount
	}
	if count != 32 || math.Abs(out-plan.Productions[0].OutputCount) > 1e-6 {
		t.Fatal("修改了实单产量或机数")
	}
	for _, trial := range []struct {
		belt   int
		narrow bool
	}{{1, false}, {2, true}, {3, true}} {
		whole, parents, err := subdivideWideRecipes(ctx, site, trial.belt, trial.narrow)
		if err != nil || len(parents) != 0 || !reflect.DeepEqual(whole, site) {
			t.Fatalf("原尺寸回退被改写：%+v %v %v", trial, parents, err)
		}
	}
}
