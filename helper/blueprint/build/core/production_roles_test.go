package build

// 文件职责：独立核对油氢循环、同品供剂与端口角色。使用：从求解产线进入实际蓝图机器带。边界：原版计量均以手算分数断言。
import (
	"DysonSphereBox/helper/quant"
	"math/big"
	"testing"
)

// TestOilLoopAndSprayRoles 职责：验证七次每分钟的闭环与各档喷涂。使用：毛流和跨线净流核验。边界：启动引子不占外供边。
func TestOilLoopAndSprayRoles(t *testing.T) {
	d, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		points, id int
		dose       string
	}{{"none", 0, 0, "0"}, {"one", 1, 1141, "49/12"}, {"two", 2, 1142, "49/24"}, {"four", 4, 1143, "49/60"}} {
		t.Run(tc.name, func(t *testing.T) {
			scheme := quant.Scheme{SchemeForRecipe: make([]quant.RecipeScheme, len(d.Recipes))}
			fixed := []quant.FixedSupply{{ItemID: 1006, RateExact: "7", Mode: "exact"}}
			if tc.points > 0 {
				for _, id := range []int{58, 121} {
					scheme.SchemeForRecipe[d.RecipeByID[id]] = quant.RecipeScheme{ProductionMode: 1, IncreasePoints: tc.points}
				}
				fixed = append(fixed, quant.FixedSupply{ItemID: tc.id, RateExact: tc.dose, Mode: "exact"})
			}
			deliver := false
			req := quant.Request{Scheme: scheme, FixedSupplies: fixed, Targets: []quant.Target{{ItemID: 1109, RateExact: "7"}}, PinnedRecipes: []quant.PinnedRecipe{{RecipeID: 121, MainItemID: 1114, RateExact: "7", DeliverProduct: &deliver}, {RecipeID: 58, MainItemID: 1109, RateExact: "7", DeliverProduct: &deliver}}}
			_, plan, lines := solveLines(t, req)
			if len(lines) != 2 {
				t.Fatalf("闭环出现额外产线 %d", len(lines))
			}
			dose := new(big.Rat)
			for _, p := range lines {
				recipe, err := datasetRecipeForProduction(d, p)
				if err != nil {
					t.Fatal(err)
				}
				flows, err := productionMaterialFlows(p, recipe)
				if err != nil {
					t.Fatal(err)
				}
				item := 1114
				if p.RecipeID == 58 {
					item = 1120
				}
				requireFraction(t, flows.recycle[item], "14")
				requireFraction(t, p.facts.ExpectedGrossOutputs[item], "21")
				requireFraction(t, p.facts.ExpectedNetOutputs[item], "7")
				if tc.points > 0 {
					v, err := productionRoleInputRate(p, recipe, tc.id, sprayInputRole)
					if err != nil {
						t.Fatal(err)
					}
					dose.Add(dose, v)
				}
			}
			requireFraction(t, dose, tc.dose)
			if tc.points == 0 {
				v, err := quant.ParseExactNumber(plan.PowerMWExact)
				if err != nil {
					t.Fatal(err)
				}
				requireFraction(t, v, "112/125")
			}
			internal := map[int]*big.Rat{}
			for _, e := range plan.FlowGraph.Edges {
				if e.FlowKind == "internal" {
					internal[e.ItemID] = edgeAmount(e)
				}
			}
			requireFraction(t, internal[1114], "7")
			requireFraction(t, internal[1120], "7")
		})
	}
}

// TestProductAndIngredientAsSpray 职责：核验自产剂与配方原料兼供剂。使用：蓝图入料口、喷涂口及自回流。边界：每份跨线需求仅计一次。
func TestProductAndIngredientAsSpray(t *testing.T) {
	d, err := quant.LoadDataset("Vanilla")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		recipe, item int
		target       string
	}{{106, 1141, "25/24"}, {107, 1142, "9/8"}} {
		scheme := quant.Scheme{SchemeForRecipe: make([]quant.RecipeScheme, len(d.Recipes))}
		scheme.SchemeForRecipe[d.RecipeByID[tc.recipe]] = quant.RecipeScheme{ProductionMode: 2, IncreasePoints: 1}
		req := quant.Request{Scheme: scheme, Targets: []quant.Target{{ItemID: tc.item, RateExact: tc.target}}}
		if tc.recipe == 107 {
			req.Settings.MineralizeList = map[string]bool{"增产剂 Mk.I": true, "金刚石": true}
		}
		_, _, lines := solveLines(t, req)
		seen := false
		for _, p := range lines {
			if p.RecipeID != tc.recipe {
				continue
			}
			seen = true
			r, err := datasetRecipeForProduction(d, p)
			if err != nil {
				t.Fatal(err)
			}
			flow, err := productionMaterialFlows(p, r)
			if err != nil {
				t.Fatal(err)
			}
			requireFraction(t, p.facts.RunsPerMinute, "1")
			requireFraction(t, flow.outputs[0], "9/8")
			dose, err := productionRoleInputRate(p, r, 1141, sprayInputRole)
			if err != nil {
				t.Fatal(err)
			}
			if tc.recipe == 106 {
				requireFraction(t, dose, "0")
				requireFraction(t, flow.recycle[1141], "1/12")
				requireFraction(t, p.facts.OutputPerMinute, "25/24")
			} else {
				raw, err := productionRoleInputRate(p, r, 1141, recipeInputRole)
				if err != nil {
					t.Fatal(err)
				}
				requireFraction(t, dose, "1/4")
				requireFraction(t, raw, "2")
				requireFraction(t, flow.inputs[0], "2")
				requireFraction(t, p.facts.ExpectedNetInputs[1141], "9/4")
			}
		}
		if !seen {
			t.Fatal("产线缺失")
		}
	}
}
