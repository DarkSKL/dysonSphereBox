package quant

// 文件职责：核对原版配方的余料加工收支；使用：量化回归；边界：仅检查数学流量，不代替施工与实机验收。

import (
	"slices"
	"testing"
)

// BenchmarkByproductCandidates 度量一次完整成品菜单试算的耗时与分配，不包含选档和蓝图布局。
func BenchmarkByproductCandidates(b *testing.B) {
	req := whiteMatrixPreviewRequest(b)
	b.ReportAllocs()
	for b.Loop() {
		_, products, err := ByproductCandidates(b.Context(), req, false)
		if err != nil || len(products) == 0 {
			b.Fatalf("加工候选缺失：%v", err)
		}
	}
}

// TestByproductCandidatesWhiteMatrix 职责：验证万白主订单的可选反物质加工；使用：比较补料和仅余料的独立试算；边界：选项不受已勾选顺序及施工限产干扰。
func TestByproductCandidatesWhiteMatrix(t *testing.T) {
	req := whiteMatrixPreviewRequest(t)
	req = req.WithByproductProducts([]int{1803}, false).WithByproductOutputLimits(map[int]float64{1803: 0})
	base, err := Solve(t.Context(), req.WithByproductProducts(nil, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, onlySurplus := range []bool{false, true} {
		leftovers, products, err := ByproductCandidates(t.Context(), req, onlySurplus)
		if err != nil || !slices.Equal(leftovers, base.Leftovers) || byproductTestRate(leftovers, 1122) <= 0 {
			t.Fatalf("预览应从万白主单的真实净余料起算：%v，主单 %v，错误 %v", leftovers, base.Leftovers, err)
		}
		for _, id := range []int{1803, 1608, 1301} {
			actual, err := Solve(t.Context(), req.WithByproductProducts([]int{id}, onlySurplus).WithByproductOutputLimits(nil))
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(products, func(target Target) bool { return target.ItemID == id })
			wantIncluded := !onlySurplus && id != 1301
			if (i >= 0) != wantIncluded || (len(actual.ByproductTargets) != 0) != wantIncluded ||
				wantIncluded && products[i] != actual.ByproductTargets[0] {
				t.Fatalf("仅余料=%v，物品 %d：候选 %v，实际独立试算 %v", onlySurplus, id, products, actual.ByproductTargets)
			}
		}
	}
	req.Targets = []Target{{ItemID: 1120, RatePerMinute: 60}}
	leftovers, products, err := ByproductCandidates(t.Context(), req, false)
	if err != nil || byproductTestRate(leftovers, 1122) > 0 || byproductTestRate(leftovers, 1114) <= 0 ||
		!slices.ContainsFunc(products, func(target Target) bool { return target.ItemID == 1115 }) ||
		slices.ContainsFunc(products, func(target Target) bool { return target.ItemID == 1803 || target.ItemID == 1608 }) {
		t.Fatalf("换成氢目标后应按余油改列塑料等成品：余料 %v，成品 %v，错误 %v", leftovers, products, err)
	}
}

// TestByproductCandidatesWithSelectedRecipe 职责：校验配方选择、供给设置和直接净投入；使用：通过剩余精炼油试算；边界：不猜测其他配方，不选只在辅料上游间接耗余料的成品。
func TestByproductCandidatesWithSelectedRecipe(t *testing.T) {
	d, err := LoadDataset("")
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Targets: []Target{{ItemID: 1120, RatePerMinute: 30}}}
	for _, tc := range []struct {
		name         string
		req          Request
		onlySurplus  bool
		wantGraphite bool
		wantPlastic  bool
	}{
		{name: "默认配方只补料", req: req, wantPlastic: true},
		{name: "默认配方仅余料", req: req, onlySurplus: true},
		{name: "指定裂解", req: Request{
			Targets: req.Targets,
			Scheme:  Scheme{ItemRecipeChoices: map[string]int{"高能石墨": slices.Index(d.Choices["高能石墨"], d.RecipeByID[58]) + 1}},
		}, onlySurplus: true, wantGraphite: true},
		{name: "指定外供", req: Request{
			Targets:  req.Targets,
			Settings: Settings{MineralizeList: map[string]bool{"塑料": true}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			leftovers, products, err := ByproductCandidates(t.Context(), tc.req, tc.onlySurplus)
			contains := func(id int) bool {
				return slices.ContainsFunc(products, func(target Target) bool { return target.ItemID == id })
			}
			if err != nil || byproductTestRate(leftovers, 1114) != 60 || contains(1109) != tc.wantGraphite ||
				contains(1115) != tc.wantPlastic || contains(1118) {
				t.Fatalf("当前配方和直耗余料未正确生效：余料 %v，成品 %v，错误 %v", leftovers, products, err)
			}
		})
	}
}

// BenchmarkByproductCandidatesWhiteMatrix 职责：测量万白补料候选预览；使用：跟踪打开下拉所需量化时间；边界：不测存档扫描和施工。
func BenchmarkByproductCandidatesWhiteMatrix(b *testing.B) {
	req := whiteMatrixPreviewRequest(b)
	for b.Loop() {
		if _, _, err := ByproductCandidates(b.Context(), req, false); err != nil {
			b.Fatal(err)
		}
	}
}

// whiteMatrixPreviewRequest 职责：组装万白净余料样例；使用：候选回归测试；边界：按支持情况全配方增产，不需要本地存档。
func whiteMatrixPreviewRequest(t testing.TB) Request {
	t.Helper()
	d, err := LoadDataset("")
	if err != nil {
		t.Fatal(err)
	}
	req := Request{
		Targets: []Target{{ItemID: 6006, RatePerMinute: 10000}},
		Settings: Settings{
			DirectResourceItemIDs: []int{1003},
			MineralizeList:        map[string]bool{"临界光子": true},
		},
		Scheme: Scheme{SchemeForRecipe: make([]RecipeScheme, len(d.Recipes))},
	}
	for i, recipe := range d.Recipes {
		if recipe.Proliferator&2 != 0 {
			req.Scheme.SchemeForRecipe[i] = RecipeScheme{ProductionMode: 2, IncreasePoints: 4}
		}
	}
	return req
}

// TestByproductProductsUsesOriginalNetSurplus 职责：验证扣除原订单的余料、顺序竞争和补料上游；使用：等量比较供需图及原料；边界：不低估同种余料的间接用量。
func TestByproductProductsUsesOriginalNetSurplus(t *testing.T) {
	request := Request{
		Targets:  []Target{{ItemID: 1120, RatePerMinute: 30}, {ItemID: 1114, RatePerMinute: 15}},
		Settings: Settings{MineralizeList: map[string]bool{"精炼油": true}},
	}
	base, err := Solve(t.Context(), request)
	if err != nil || byproductTestRate(base.Leftovers, 1114) != 45 {
		t.Fatalf("氢主线应剩余 45 精炼油，实际 %v，错误 %v", base.Leftovers, err)
	}
	tests := []struct {
		name        string
		ids         []int
		onlySurplus bool
		want        []Target
		coal        float64
		plastic     float64
	}{
		{name: "只用净余料时无石墨", ids: []int{1115}, onlySurplus: true},
		{name: "先塑料吃掉全部精炼油", ids: []int{1115, 1116, 1115}, want: []Target{{1115, 22.5}}, coal: 45, plastic: 22.5},
		{name: "顺序反转则硫酸优先", ids: []int{1116, 1115}, want: []Target{{1116, 30}}},
		{name: "有机晶体的塑料也消耗余油", ids: []int{1117}, want: []Target{{1117, 9}}, coal: 36, plastic: 18},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Solve(t.Context(), request.WithByproductProducts(tc.ids, tc.onlySurplus))
			if err != nil || !slices.Equal(got.ByproductTargets, tc.want) {
				t.Fatalf("额外交付 %v，应为 %v，错误 %v", got.ByproductTargets, tc.want, err)
			}
			if len(got.Targets) != len(request.Targets)+len(tc.want) || !slices.Equal(got.Targets[:len(request.Targets)], request.Targets) {
				t.Fatalf("原目标未保留：%v", got.Targets)
			}
			if len(tc.want) == 0 {
				if got.PlanID != base.PlanID || got.FlowGraph.Digest != base.FlowGraph.Digest {
					t.Fatal("没有可加工余料时，不应改变原方案")
				}
				return
			}
			if got.Amounts["氢"] != base.Amounts["氢"] || byproductTestRate(got.RawInputs, 1007) != byproductTestRate(base.RawInputs, 1007) || byproductTestRate(got.RawInputs, 1114) != 0 || byproductTestRate(got.Leftovers, 1114) != 0 {
				t.Fatalf("原主线改变或精炼油未使用真实剩余：执行量 %v，原料 %v，余料 %v", got.Amounts, got.RawInputs, got.Leftovers)
			}
			if byproductTestRate(got.RawInputs, 1006) != tc.coal || got.Amounts["塑料"] != tc.plastic {
				t.Fatalf("补料未按所选配方生产：执行量 %v，原料 %v", got.Amounts, got.RawInputs)
			}
		})
	}
}

// TestByproductProductsKeepsNewCoproductsOutOfBudget 职责：检查净配方抵扣与原余量隔离；使用：用 X 射线裂解的回氢复现；边界：新增氢只留在最终收支，不给下一个可选工序造料。
func TestByproductProductsKeepsNewCoproductsOutOfBudget(t *testing.T) {
	d, err := LoadDataset("")
	if err != nil {
		t.Fatal(err)
	}
	choice := slices.Index(d.Choices["高能石墨"], d.RecipeByID[58]) + 1
	request := Request{
		Targets: []Target{{ItemID: 1120, RatePerMinute: 30}},
		Scheme:  Scheme{ItemRecipeChoices: map[string]int{"高能石墨": choice}},
	}
	for _, onlySurplus := range []bool{true, false} {
		got, err := Solve(t.Context(), request.WithByproductProducts([]int{1109, 1801}, onlySurplus))
		want := []Target{{ItemID: 1109, RatePerMinute: 60}}
		if err != nil || !slices.Equal(got.ByproductTargets, want) || byproductTestRate(got.Leftovers, 1120) != 60 || byproductTestRate(got.RawInputs, 1007) != 60 {
			t.Fatalf("只能用原有精炼油裂解出 60 石墨，氢需保留为剩余，实际交付 %v，剩余 %v，原料 %v，错误 %v", got.ByproductTargets, got.Leftovers, got.RawInputs, err)
		}
		if !slices.ContainsFunc(got.Productions, func(p Production) bool { return p.RecipeID == 58 && p.OutputCount == 60 }) {
			t.Fatalf("未实际使用所选裂解配方：%v", got.Productions)
		}
	}
	locked := request.WithUnlockedRecipes(func(id int) bool { return id == 16 })
	got, err := Solve(t.Context(), locked.WithByproductProducts([]int{1109}, true))
	if err != nil || len(got.ByproductTargets) != 0 || byproductTestRate(got.Leftovers, 1114) != 60 {
		t.Fatalf("锁定的可选配方不应影响原订单：目标 %v，余料 %v，错误 %v", got.Targets, got.Leftovers, err)
	}
}

// TestByproductProductsReusesEquivalentProduction 职责：核对同配方的联产单位合并；使用：裂解线加产石墨；边界：额外交付按石墨计，设备按合并后的执行量取整。
func TestByproductProductsReusesEquivalentProduction(t *testing.T) {
	d, err := LoadDataset("")
	if err != nil {
		t.Fatal(err)
	}
	cracking := d.RecipeByID[58]
	request := Request{
		Targets: []Target{{1120, 60}, {1109, 10}},
		Scheme: Scheme{
			ItemRecipeChoices: map[string]int{
				"氢":    slices.Index(d.Choices["氢"], cracking) + 1,
				"高能石墨": slices.Index(d.Choices["高能石墨"], cracking) + 1,
			},
			CostWeight: CostWeight{ItemExtraCost: map[string]ItemCost{"高能石墨": {OverflowCost: 100}}},
		},
	}
	got, err := Solve(t.Context(), request.WithByproductProducts([]int{1109}, true).
		WithByproductOutputLimits(map[int]float64{1109: 1}))
	if err != nil {
		t.Fatal(err)
	}
	var crackingLines []Production
	for _, p := range got.Productions {
		if p.RecipeID == 58 {
			crackingLines = append(crackingLines, p)
		}
	}
	if len(crackingLines) != 1 || crackingLines[0].MachineCount != 1 ||
		crackingLines[0].MainItemID != 1120 || crackingLines[0].OutputCount != 11 {
		t.Fatalf("原裂解线应合并为一台，每分钟净产 11 氢：%+v", crackingLines)
	}
	if !slices.Equal(got.Targets, []Target{{1120, 60}, {1109, 10}, {1109, 1}}) ||
		!slices.Equal(got.ByproductTargets, []Target{{1109, 1}}) ||
		byproductTestRate(got.Leftovers, 1114) != 89 || byproductTestRate(got.Leftovers, 1120) != 1 {
		t.Fatalf("主单及额外交付应分别入账：目标 %v，额外 %v，余料 %v", got.Targets, got.ByproductTargets, got.Leftovers)
	}
}

// TestByproductProductsKeepsAuxiliarySupplySettings 职责：验证补料遵守存档与外供设置；使用：量化可选工序回归；边界：不把锁定的辅料默认变为外供。
func TestByproductProductsKeepsAuxiliarySupplySettings(t *testing.T) {
	request := Request{Targets: []Target{{ItemID: 1120, RatePerMinute: 30}}}.
		WithUnlockedRecipes(func(id int) bool { return id == 16 || id == 23 }).
		WithByproductProducts([]int{1115}, false)
	locked, err := Solve(t.Context(), request)
	if err != nil || len(locked.ByproductTargets) != 0 || byproductTestRate(locked.Leftovers, 1114) != 60 {
		t.Fatalf("默认不补供未解锁的石墨：交付 %v，剩余 %v，错误 %v", locked.ByproductTargets, locked.Leftovers, err)
	}
	request.Settings.MineralizeList = map[string]bool{"高能石墨": true}
	external, err := Solve(t.Context(), request)
	if err != nil || !slices.Equal(external.ByproductTargets, []Target{{ItemID: 1115, RatePerMinute: 30}}) ||
		byproductTestRate(external.RawInputs, 1109) != 30 || !slices.Equal(external.ExternalInputItemIDs, []int{1109}) {
		t.Fatalf("仅消耗玩家明确外供的石墨：交付 %v，原料 %v，错误 %v", external.ByproductTargets, external.RawInputs, err)
	}
}

// TestByproductProductsDoesNotReplenishAllConsumedSurplus 职责：排除补料补回全部余料的候选；使用：质能储存补氢回产反物质回归；边界：不得为伪加工新增临界光子需求。
func TestByproductProductsDoesNotReplenishAllConsumedSurplus(t *testing.T) {
	d, err := LoadDataset("")
	if err != nil {
		t.Fatal(err)
	}
	request := Request{
		Targets: []Target{{ItemID: 1120, RatePerMinute: 60}},
		// 这里上游精炼油明确外供，排除等离子精炼为其他辅料联产氢的支路。
		Settings: Settings{MineralizeList: map[string]bool{"精炼油": true}},
		Scheme: Scheme{ItemRecipeChoices: map[string]int{
			"氢": slices.Index(d.Choices["氢"], d.RecipeByID[74]) + 1,
		}},
	}
	base, err := Solve(t.Context(), request)
	if err != nil || byproductTestRate(base.Leftovers, 1122) != 60 {
		t.Fatalf("主单应有 60 反物质余料：%v，错误 %v", base.Leftovers, err)
	}
	got, err := Solve(t.Context(), request.WithByproductProducts([]int{1803}, false))
	if err != nil || len(got.ByproductTargets) != 0 || got.FlowGraph.Digest != base.FlowGraph.Digest {
		t.Fatalf("一比一补回全部余料不应增加生产：额外交付 %v，剩余 %v，原料 %v，错误 %v", got.ByproductTargets, got.Leftovers, got.RawInputs, err)
	}
	leftovers, candidates, err := ByproductCandidates(t.Context(), request, false)
	if err != nil || !slices.Equal(leftovers, base.Leftovers) ||
		slices.ContainsFunc(candidates, func(target Target) bool { return target.ItemID == 1803 }) {
		t.Fatalf("一比一补回余料也不应进入候选：余料 %v，成品 %v，错误 %v", leftovers, candidates, err)
	}
}

// byproductTestRate 职责：汇总指定物品的量化字段；使用：比较回归测试的原料及余料；边界：不涉及设施或路线容量。
func byproductTestRate(rows []ItemRate, id int) float64 {
	var result float64
	for _, row := range rows {
		if row.ItemID == id {
			result += row.RatePerMinute
		}
	}
	return result
}
